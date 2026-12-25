# CLI con Cobra

> Plantilla validada: `templates/cobra-cli/main.go` compila y pasa `go vet` +
> `golangci-lint` con `github.com/spf13/cobra v1.10.2` sobre Go 1.27.5.

## 1. Estructura

```
cmd/app/main.go          # func main() { if err := cli.Execute(); err != nil { os.Exit(...) } }
internal/cli/root.go     # comando raíz, flags globales, construcción del logger
internal/cli/serve.go    # subcomando con su RunE y sus flags
internal/cli/version.go
```

Cobra no impone estructura, pero un `main.go` de 600 líneas con 12 comandos es
el resultado por defecto si no la eliges tú. **Un fichero por comando.**

## 2. Las cinco reglas que evitan los fallos clásicos

1. **`RunE`, nunca `Run`.** `RunE` propaga el error y Cobra imprime el uso
   correcto; con `Run` acabas con `os.Exit` dentro del comando (imposible de
   testear y con código de salida mentiroso).
2. **`SilenceUsage`/`SilenceErrors` y decisión en `main`.** Si no, un error de
   negocio imprime 40 líneas de ayuda y el operador no ve el mensaje real.
3. **`ExecuteContext` + `signal.NotifyContext`.** El `ctx` del comando se
   cancela con Ctrl-C y se propaga a todo lo que el comando haga.
4. **Construir el árbol en una función** (`newRootCmd()`), no en `init()`:
   así puedes testear comandos con `cmd.SetArgs([]string{...})`.
5. **Flags persistentes vs locales**: globales en `PersistentFlags()` (log
   level, config), del subcomando en `Flags()`.

## 3. Códigos de salida que significan algo

```go
type usageError struct{ err error }

func main() {
    if err := root.Execute(); err != nil {
        var ue usageError
        if errors.As(err, &ue) {
            os.Exit(2)   // invocación incorrecta (bandera/argumento)
        }
        os.Exit(1)       // fallo de ejecución
    }
}
```

Un script que envuelve tu CLI necesita distinguir "lo llamaste mal" de "falló".
Si todo sale con código 1, el operador no puede automatizar reacción.

## 4. Cobra vs urfave/cli vs stdlib

| Opción | Última release | Cuándo |
|---|---|---|
| **cobra** v1.10.2 (2025-12) | `github.com/spf13/cobra` | subcomandos, generación de completions, ecosistema enorme (kubectl, hugo) |
| **urfave/cli** v3.16.2 (2026-12) | `github.com/urfave/cli/v3` | API más simple, sin generador; buena opción si no necesitas completions |
| **flag (stdlib)** | 1.27.5 | un binario con 3 flags; cero dependencias |

Con menos de ~5 flags y sin subcomandos, `flag` gana: no necesitas dependencia,
ni generador de completions, ni un DSL de ayuda.

## 5. Configuración en una CLI

Precedencia recomendada (de menor a mayor prioridad):
`defaults` → `fichero` → `variables de entorno` → `flags`.

Cobra + `viper` es el combo clásico, pero `viper` es una variable global
mutable por diseño (`viper.GetString` en cualquier parte). Si lo usas:
encapsúlalo detrás de un `Load() (Config, error)` que devuelva un struct, y
valida una sola vez. Alternativa más ligera y explícita: `koanf` v2.4.1.

## 6. Salida de la CLI: stdout vs stderr

- **Datos** → stdout (lo que un script puede pipear: JSON, IDs, rutas).
- **Logs, progreso, errores, uso** → stderr.
- `--json` como flag para salida legible por máquina; texto por defecto para humanos.
- Nunca mezcles: `programa > out.txt` debe dejar `out.txt` con solo datos.

```go
fmt.Fprintln(cmd.OutOrStdout(), version)   // testeable: cmd.SetOut(buf)
log := slog.New(slog.NewTextHandler(cmd.ErrOrStderr(), nil))
```

## 7. Tests de una CLI

```go
func TestServeRequiresConfig(t *testing.T) {
    cmd := newRootCmd()
    buf := new(bytes.Buffer)
    cmd.SetOut(buf)
    cmd.SetErr(buf)
    cmd.SetArgs([]string{"serve"})     // sin --config

    err := cmd.Execute()
    if err == nil {
        t.Fatal("esperaba error por falta de --config")
    }
    var ue usageError
    if !errors.As(err, &ue) {
        t.Fatalf("quiero usageError, tengo %T", err)
    }
}
```

Sin `init()` y con `SetOut`/`SetErr`/`SetArgs`, la CLI entera es testeable sin
lanzar un proceso.

## 8. Checklist CLI

- [ ] `RunE` en todos los comandos; sin `os.Exit` fuera de `main`.
- [ ] `ExecuteContext` con `signal.NotifyContext`.
- [ ] Árbol construido en funciones, testeable con `SetArgs`.
- [ ] Datos por stdout, logs por stderr, `--json` opcional.
- [ ] Códigos de salida distintos para uso vs ejecución.
- [ ] `--version` inyectado por `-ldflags` (no hardcodeado).
- [ ] Ayuda con ejemplos reales (`Example:` en cada comando).
- [ ] Flags validados antes de tocar red/disco.
