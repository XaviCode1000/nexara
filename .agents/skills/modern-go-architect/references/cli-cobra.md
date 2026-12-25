# CLI with Cobra

> Validated template: `templates/cobra-cli/main.go` compiles and passes `go vet` +
> `golangci-lint` with `github.com/spf13/cobra v1.10.2` on Go 1.27.5.

## 1. Structure

```
cmd/app/main.go          # func main() { if err := cli.Execute(); err != nil { os.Exit(...) } }
internal/cli/root.go     # root command, global flags, logger construction
internal/cli/serve.go    # subcommand with its RunE and its flags
internal/cli/version.go
```

Cobra imposes no structure, but a 600-line `main.go` with 12 commands is
the default result if you do not choose one yourself. **One file per command.**

## 2. The five rules that avoid classic failures

1. **`RunE`, never `Run`.** `RunE` propagates the error and Cobra prints the correct
   usage; with `Run` you end up with `os.Exit` inside the command (impossible to
   test and with a lying exit code).
2. **`SilenceUsage`/`SilenceErrors` and a decision in `main`.** Otherwise a business
   error prints 40 lines of help and the operator does not see the real message.
3. **`ExecuteContext` + `signal.NotifyContext`.** The command's `ctx` is
   canceled with Ctrl-C and propagated to everything the command does.
4. **Build the tree in a function** (`newRootCmd()`), not in `init()`:
   that way you can test commands with `cmd.SetArgs([]string{...})`.
5. **Persistent vs local flags**: globals in `PersistentFlags()` (log
   level, config), subcommand flags in `Flags()`.

## 3. Exit codes that mean something

```go
type usageError struct{ err error }

func main() {
    if err := root.Execute(); err != nil {
        var ue usageError
        if errors.As(err, &ue) {
            os.Exit(2)   // incorrect invocation (flag/argument)
        }
        os.Exit(1)       // execution failure
    }
}
```

A script wrapping your CLI needs to distinguish "you called it wrong" from "it failed".
If everything exits with code 1, the operator cannot automate a reaction.

## 4. Cobra vs urfave/cli vs stdlib

| Option | Latest release | When |
|---|---|---|
| **cobra** v1.10.2 (2025-12) | `github.com/spf13/cobra` | subcommands, completion generation, huge ecosystem (kubectl, hugo) |
| **urfave/cli** v3.16.2 (2026-12) | `github.com/urfave/cli/v3` | simpler API, no generator; good option if you do not need completions |
| **flag (stdlib)** | 1.27.5 | a binary with 3 flags; zero dependencies |

With fewer than ~5 flags and no subcommands, `flag` wins: you need no dependency,
no completion generator, no help DSL.

## 5. Configuration in a CLI

Recommended precedence (lowest to highest priority):
`defaults` → `file` → `environment variables` → `flags`.

Cobra + `viper` is the classic combo, but `viper` is a mutable global
variable by design (`viper.GetString` anywhere). If you use it:
encapsulate it behind a `Load() (Config, error)` that returns a struct, and
validate once. Lighter, explicit alternative: `koanf` v2.4.1.

## 6. CLI output: stdout vs stderr

- **Data** → stdout (what a script can pipe: JSON, IDs, paths).
- **Logs, progress, errors, usage** → stderr.
- `--json` as a flag for machine-readable output; text by default for humans.
- Never mix them: `program > out.txt` must leave `out.txt` with data only.

```go
fmt.Fprintln(cmd.OutOrStdout(), version)   // testable: cmd.SetOut(buf)
log := slog.New(slog.NewTextHandler(cmd.ErrOrStderr(), nil))
```

## 7. Testing a CLI

```go
func TestServeRequiresConfig(t *testing.T) {
    cmd := newRootCmd()
    buf := new(bytes.Buffer)
    cmd.SetOut(buf)
    cmd.SetErr(buf)
    cmd.SetArgs([]string{"serve"})     // without --config

    err := cmd.Execute()
    if err == nil {
        t.Fatal("expected an error for missing --config")
    }
    var ue usageError
    if !errors.As(err, &ue) {
        t.Fatalf("want usageError, got %T", err)
    }
}
```

Without `init()` and with `SetOut`/`SetErr`/`SetArgs`, the whole CLI is testable without
launching a process.

## 8. CLI checklist

- [ ] `RunE` on all commands; no `os.Exit` outside `main`.
- [ ] `ExecuteContext` with `signal.NotifyContext`.
- [ ] Tree built in functions, testable with `SetArgs`.
- [ ] Data on stdout, logs on stderr, optional `--json`.
- [ ] Distinct exit codes for usage vs execution.
- [ ] `--version` injected by `-ldflags` (not hardcoded).
- [ ] Help with real examples (`Example:` on each command).
- [ ] Flags validated before touching network/disk.
