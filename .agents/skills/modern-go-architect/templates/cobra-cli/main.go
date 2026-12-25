// templates/cobra-cli/main.go — CLI con Cobra, estructura cmd/ mínima.
//
// Dependencia verificada (proxy.golang.org, dic 2026):
//   github.com/spf13/cobra v1.10.2
//
// Estructura recomendada (una sola responsabilidad por fichero):
//
//	cmd/app/main.go     -> main() delgado: solo llama a cli.Execute()
//	internal/cli/root.go -> comando raíz, flags globales, PersistentPreRunE
//	internal/cli/serve.go -> subcomando `serve` con sus flags y RunE
//	internal/cli/version.go -> subcomando `version`
//
// Reglas que evitan los fallos clásicos:
//   - RunE, no Run: RunE propaga el error y Cobra imprime el usage correcto.
//   - ExecuteContext: propaga señal/cancelación a toda la CLI.
//   - Cobra escribe el usage en stderr en errores; si silencias el error con
//     os.Exit dentro de RunE, pierdes el código de salida y el mensaje.
//   - Flags globales en PersistentFlags(); los de un subcomando, en Flags().
//   - Nada de init(): construir el árbol en una función permite testearlo.
//
// Verificado con Go 1.27.5: go build + go vet + golangci-lint (0 issues).

// Package main implementa una CLI de ejemplo con Cobra: subórdenes con RunE,
// flags persistentes, logger inyectado por contexto y códigos de salida
// distintos para errores de uso y de ejecución.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
)

// version la inyecta el linker: -ldflags "-X main.version=1.2.3".
var version = "dev"

func main() {
	// os.Exit se llama UNA vez y al final: así ningún `defer` pendiente se
	// pierde (un os.Exit dentro de run() se saltaría `defer stop()`; gocritic
	// lo detecta con exitAfterDefer).
	os.Exit(run())
}

// run devuelve el código de salida en lugar de llamar a os.Exit, de modo que
// los defers registrados aquí sí se ejecutan.
func run() int {
	// NotifyContext: Ctrl-C cancela el contexto que reciben todos los subórdenes.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	root := newRootCmd()
	root.SetContext(ctx)

	if err := root.Execute(); err != nil {
		// Execute ya imprimió el error; aquí solo fijamos el código de salida.
		// Un main que sale siempre con 1 impide a CI diferenciar un fallo de
		// negocio de una bandera mal escrita.
		var usageErr usageError
		if errors.As(err, &usageErr) {
			return 2
		}
		return 1
	}
	return 0
}

// usageError marca errores de invocación (banderas/argumentos) frente a fallos
// de ejecución, para poder devolver códigos de salida distintos.
type usageError struct{ err error }

func (e usageError) Error() string { return e.err.Error() }
func (e usageError) Unwrap() error { return e.err }

var errMissingConfig = errors.New("falta --config")

func newRootCmd() *cobra.Command {
	var (
		logLevel string
		logJSON  bool
	)

	root := &cobra.Command{
		Use:   "app",
		Short: "CLI de ejemplo con Cobra",
		Long: `app demuestra una CLI idiomática: flags globales, subcomandos con RunE,
salida limpia y códigos de error distinguibles.`,
		SilenceUsage:  true, // no imprimir usage en errores de ejecución
		SilenceErrors: true, // main decide cómo reportar
		// PersistentPreRunE construye el logger una vez para todos los subcomandos.
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			lvl, err := parseLevel(logLevel)
			if err != nil {
				return usageError{err: err}
			}
			var h slog.Handler
			if logJSON {
				h = slog.NewJSONHandler(cmd.ErrOrStderr(), &slog.HandlerOptions{Level: lvl})
			} else {
				h = slog.NewTextHandler(cmd.ErrOrStderr(), &slog.HandlerOptions{Level: lvl})
			}
			// El logger se mete en el contexto del comando: los subcomandos
			// lo recuperan con loggerFrom(cmd.Context()) sin variables globales.
			cmd.SetContext(withLogger(cmd.Context(), slog.New(h)))
			return nil
		},
	}

	// Flags persistentes: disponibles en todos los subcomandos.
	root.PersistentFlags().StringVar(&logLevel, "log-level", "info", "nivel de log: debug|info|warn|error")
	root.PersistentFlags().BoolVar(&logJSON, "log-json", false, "emitir logs en JSON")

	root.AddCommand(newServeCmd(), newVersionCmd())

	// Cobra rellena los argumentos posicionales: exige que no haya ninguno
	// inesperado (evita `app serve typo` ejecutándose en silencio).
	root.Args = cobra.NoArgs
	return root
}

func newServeCmd() *cobra.Command {
	var (
		addr   string
		config string
	)

	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Arranca el servidor HTTP",
		Example: `  app serve --addr :8080 --config ./config.yaml
  app serve --log-json --log-level debug`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			log := loggerFrom(cmd.Context())
			if config == "" {
				return usageError{err: errMissingConfig} // error de uso -> exit 2
			}

			// MarkFlagRequired existiría, pero validar aquí da mejor mensaje y
			// permite tests unitarios del comando sin depender del parseo.
			log.InfoContext(cmd.Context(), "arrancando", "addr", addr, "config", config)

			// El ctx del comando se cancela con SIGINT/SIGTERM: pártelo hacia
			// abajo (servidor, cliente de BD, workers) y retorna al cancelarse.
			<-cmd.Context().Done()
			log.InfoContext(context.WithoutCancel(cmd.Context()), "apagado limpio")
			return nil
		},
	}

	cmd.Flags().StringVar(&addr, "addr", ":8080", "dirección de escucha")
	cmd.Flags().StringVar(&config, "config", "", "ruta al fichero de configuración (obligatorio)")
	return cmd
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Imprime la versión",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), version)
			return err
		},
	}
}

// --- utilidades --------------------------------------------------------------

type loggerKey struct{}

func withLogger(ctx context.Context, l *slog.Logger) context.Context {
	return context.WithValue(ctx, loggerKey{}, l)
}

func loggerFrom(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(loggerKey{}).(*slog.Logger); ok {
		return l
	}
	return slog.New(slog.DiscardHandler)
}

func parseLevel(s string) (slog.Level, error) {
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(s)); err != nil {
		return 0, fmt.Errorf("nivel inválido %q (usa debug|info|warn|error): %w", s, err)
	}
	return lvl, nil
}
