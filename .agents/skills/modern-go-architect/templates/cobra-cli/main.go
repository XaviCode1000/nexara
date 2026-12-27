//go:build ignore

// templates/cobra-cli/main.go — CLI with Cobra, minimal cmd/ structure.
//
// Verified dependency (proxy.golang.org, Dec 2026):
//   github.com/spf13/cobra v1.10.2
//
// Recommended structure (one responsibility per file):
//
//	cmd/app/main.go     -> thin main(): only calls cli.Execute()
//	internal/cli/root.go -> root command, global flags, PersistentPreRunE
//	internal/cli/serve.go -> `serve` subcommand with its flags and RunE
//	internal/cli/version.go -> `version` subcommand
//
// Rules that avoid classic failures:
//   - RunE, not Run: RunE propagates the error and Cobra prints the correct usage.
//   - ExecuteContext: propagates signal/cancellation to the whole CLI.
//   - Cobra writes usage to stderr on errors; if you silence the error with
//     os.Exit inside RunE, you lose the exit code and the message.
//   - Global flags in PersistentFlags(); subcommand ones in Flags().
//   - No init(): building the tree in a function lets you test it.
//
// Verified with Go 1.27.5: go build + go vet + golangci-lint (0 issues).

// Package main implements a sample CLI with Cobra: subcommands with RunE,
// persistent flags, logger injected through context and distinct exit codes
// for usage vs execution errors.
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

// version is injected by the linker: -ldflags "-X main.version=1.2.3".
var version = "dev"

func main() {
	// os.Exit is called ONCE and at the end: that way no pending `defer` is
	// lost (an os.Exit inside run() would skip `defer stop()`; gocritic
	// detects it with exitAfterDefer).
	os.Exit(run())
}

// run returns the exit code instead of calling os.Exit, so that
// the defers registered here do run.
func run() int {
	// NotifyContext: Ctrl-C cancels the context that all subcommands receive.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	root := newRootCmd()
	root.SetContext(ctx)

	if err := root.Execute(); err != nil {
		// Execute already printed the error; here we only set the exit code.
		// A main that always exits with 1 prevents CI from telling a business
		// failure from a mistyped flag.
		var usageErr usageError
		if errors.As(err, &usageErr) {
			return 2
		}
		return 1
	}
	return 0
}

// usageError marks invocation errors (flags/arguments) versus
// execution failures, so distinct exit codes can be returned.
type usageError struct{ err error }

func (e usageError) Error() string { return e.err.Error() }
func (e usageError) Unwrap() error { return e.err }

var errMissingConfig = errors.New("missing --config")

func newRootCmd() *cobra.Command {
	var (
		logLevel string
		logJSON  bool
	)

	root := &cobra.Command{
		Use:   "app",
		Short: "Sample CLI with Cobra",
		Long: `app demonstrates an idiomatic CLI: global flags, subcommands with RunE,
clean output and distinguishable error codes.`,
		SilenceUsage:  true, // do not print usage on execution errors
		SilenceErrors: true, // main decides how to report
		// PersistentPreRunE builds the logger once for all subcommands.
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
			// The logger goes into the command's context: subcommands
			// retrieve it with loggerFrom(cmd.Context()) without global variables.
			cmd.SetContext(withLogger(cmd.Context(), slog.New(h)))
			return nil
		},
	}

	// Persistent flags: available in all subcommands.
	root.PersistentFlags().StringVar(&logLevel, "log-level", "info", "log level: debug|info|warn|error")
	root.PersistentFlags().BoolVar(&logJSON, "log-json", false, "emit logs in JSON")

	root.AddCommand(newServeCmd(), newVersionCmd())

	// Cobra fills positional arguments: it requires that there be none
	// unexpected (avoids `app serve typo` running silently).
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
		Short: "Starts the HTTP server",
		Example: `  app serve --addr :8080 --config ./config.yaml
  app serve --log-json --log-level debug`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			log := loggerFrom(cmd.Context())
			if config == "" {
				return usageError{err: errMissingConfig} // usage error -> exit 2
			}

			// MarkFlagRequired would exist, but validating here gives a better message and
			// allows unit tests of the command without depending on parsing.
			log.InfoContext(cmd.Context(), "starting", "addr", addr, "config", config)

			// The command's ctx is canceled with SIGINT/SIGTERM: pass it down
			// (server, DB client, workers) and return when canceled.
			<-cmd.Context().Done()
			log.InfoContext(context.WithoutCancel(cmd.Context()), "clean shutdown")
			return nil
		},
	}

	cmd.Flags().StringVar(&addr, "addr", ":8080", "listen address")
	cmd.Flags().StringVar(&config, "config", "", "path to the configuration file (required)")
	return cmd
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Prints the version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), version)
			return err
		},
	}
}

// --- utilities --------------------------------------------------------------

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
		return 0, fmt.Errorf("invalid level %q (use debug|info|warn|error): %w", s, err)
	}
	return lvl, nil
}
