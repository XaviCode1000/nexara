# Security and supply chain

> Every technical claim on this page is backed by a real run
> in Go 1.27.5 or by a concrete tool. Specific CVEs and advisories are
> queried with `govulncheck`, not from memory.

## 1. Path traversal: `os.Root`, not concatenation

```go
// WRONG: looks harmless and is not
path := filepath.Join(uploadDir, r.URL.Query().Get("name")) // "..%2F..%2Fetc%2Fpasswd"
data, err := os.ReadFile(path)

// ALSO WRONG: Clean does not protect against symlinks or races
if !strings.HasPrefix(filepath.Clean(path), uploadDir) { /* ... */ }

// RIGHT (Go 1.24+): os.Root confines all operations to the directory
root, err := os.OpenRoot(uploadDir)
if err != nil { return err }
defer root.Close()

data, err := root.ReadFile(name)   // any escape attempt fails
```

**Checked by running** (`/tmp/rootdemo`, Go 1.27.5):

```
public.txt  -> "ok\n" err=<nil>
../secret   -> blocked=true err=openat ../secret.txt: path escapes from parent
/etc/passwd -> blocked=true err=openat /etc/passwd: path escapes from parent
errors.Is(err, fs.ErrNotExist)? false
```

Two practical consequences:
- The escape error is **not** `fs.ErrNotExist`: do not map it to 404 without looking,
  because a silent 404 hides an attack attempt. Log it and respond 400.
- `os.Root` does not follow symlinks outside the tree. If you need internal
  symlinks, verify the behavior on your exact version and cover it with a test.

**Honest limit:** `os.Root` protects operations done **through it**.
An `os.ReadFile` with the original path remains vulnerable. And like any new
API, it has received fixes in patches: keep the toolchain on the latest
patch and run `govulncheck` in CI.

## 2. SQL injection: parameterization or nothing

```go
// WRONG: concatenation (and it also breaks Postgres' plan cache)
q := "SELECT * FROM items WHERE name = '" + name + "'"

// RIGHT: positional parameters
row := pool.QueryRow(ctx, `SELECT id, name FROM items WHERE name = $1`, name)

// RIGHT with sqlc: concatenation is impossible by construction
item, err := q.GetItemByName(ctx, name)
```

Rules:
- A `fmt.Sprintf` building SQL is a bug, even if the value comes from inside.
- Identifiers (table/column names) **cannot** be parameterized:
  if they are dynamic, validate them against a closed white list.
- Dynamic `ORDER BY`: same problem, same solution (white list).

## 3. SSRF and HTTP clients

```go
// WRONG: no timeout, follows redirects anywhere, including 169.254.169.254
resp, err := http.Get(userProvidedURL)

// RIGHT: own client, with limits and a redirect policy
var safeClient = &http.Client{
    Timeout: 10 * time.Second,
    Transport: &http.Transport{
        DialContext: (&net.Dialer{
            Timeout:   5 * time.Second,
            KeepAlive: 30 * time.Second,
        }).DialContext,
        TLSHandshakeTimeout:   5 * time.Second,
        ResponseHeaderTimeout: 5 * time.Second,
        MaxIdleConnsPerHost:   16,
    },
    CheckRedirect: func(req *http.Request, via []*http.Request) error {
        if len(via) >= 3 { return errors.New("too many redirects") }
        if !isAllowedHost(req.URL.Host) { return fmt.Errorf("host not allowed: %s", req.URL.Host) }
        return nil
    },
}
```

Minimum defenses against SSRF:
- white list of hosts/schemes, not black list;
- block private, loopback, link-local IPs and `169.254.169.254` (cloud metadata);
- resolve DNS and validate the IP **after** resolving (avoids partial DNS
  rebinding), or use your own `DialContext` that validates the connected IP;
- size limit with `io.LimitReader`.

**Never** `http.DefaultClient` for URLs coming from outside: it has no timeout and
its `Transport` is global and shared.

## 4. `http.Server`: the four timeouts that save the service

```go
srv := &http.Server{
    Addr:              ":8080",
    Handler:           mux,
    ReadHeaderTimeout: 5 * time.Second,   // anti-Slowloris: the default (0) is INFINITE
    ReadTimeout:       15 * time.Second,
    WriteTimeout:      15 * time.Second,
    IdleTimeout:       60 * time.Second,
    MaxHeaderBytes:    1 << 20,
    MaxHeaderValueCount: 200,             // Go 1.27: default 500
    ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
}
```

- `ReadHeaderTimeout` is the most important: without it, an attacker opens thousands of
  connections and keeps them alive sending one byte per minute.
- `WriteTimeout` must be greater than your slowest handler, or you will cut legitimate
  responses. If you serve streaming/SSE, manage it by context, not with this field.
- `MaxBytesReader` on every endpoint that reads a body:

```go
r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
// the handler detects *http.MaxBytesError and responds 413
```

**Checked in the starter:** the `TestCreateItemRejectsHugeBody` test verifies
that a large body returns 413 and not 400 or 500.

## 5. Templates: `html/template` whenever there is HTML

```go
// WRONG: XSS guaranteed with user data
fmt.Fprintf(w, "<h1>Hello %s</h1>", r.URL.Query().Get("name"))

// RIGHT: automatic contextual escaping
tmpl.Execute(w, struct{ Name string }{r.URL.Query().Get("name")}) // html/template
```

- `text/template` **does not escape**: use it only for plain text, generated SQL,
  text emails or configuration. If the destination is HTML/JS/CSS/URL, `html/template`.
- If you really need `template.HTML`, it is a conscious decision that must
  come with prior sanitization and a comment explaining why.

## 6. Modern TLS

- `crypto/tls` in Go 1.27 negotiates post-quantum hybrids by default in many
  clients; and **ML-DSA** already exists (`tls.MLDSA44/65/87`) for
  post-quantum signatures. If your compliance asks for it, it is configured in `tls.Config`.
- **Do not** pin `MinVersion` below TLS 1.2. In 1.27, TLS 1.0/1.1 are
  outside the modern path.
- **Do not** use `InsecureSkipVerify: true` "temporarily". Not even in tests against
  real services: for that, `httptest.NewTLSServer` and its `.Client()`.
- Cipher suites: leave the defaults. Choosing them by hand is how you end up with
  RC4 in 2026.

## 7. Secrets

- Never in the repository, nor in `docker-compose.yml`, nor in a `const`.
- Never in a log: review your `slog` calls so as not to dump full config structs.
  `slog.LogValuer` lets you redact sensitive fields centrally.
- Never on the command line (visible in `ps`): use a file or an environment variable.
- `runtime/secret` exists as an **experiment** (`GOEXPERIMENT=runtimesecret`)
  to reliably wipe secrets from memory. Checked that it is behind
  build constraints: **do not** use it in production yet.

## 8. Supply chain

```bash
github.com/your-org/your-project  # 1. what do I have?
go list -m -u all                # available updates
go mod verify                    # integrity of go.sum
govulncheck ./...                # vulnerabilities REACHABLE by your code
```

Why `govulncheck` and not a generic dependency scanner: it analyzes
**reachability**; a CVE in a function you never call is not your problem, and
that reduces the noise to what is actionable.

**Learn to read its output, it distinguishes three levels** (real output from this
session on a module with chi + pgx + cobra + grpc, `govulncheck v1.11.0`,
DB from 2026-12-16):

```
=== Symbol Results ===
No vulnerabilities found.

Your code is affected by 0 vulnerabilities.
This scan also found 2 vulnerabilities in packages you import and 2
vulnerabilities in modules you require, but your code doesn't appear to call
these vulnerabilities.
```

| Level | Meaning | Action |
|---|---|---|
| *affected by* | your code **calls** the vulnerable function | **critical**: update now |
| *in packages you import* | the package is imported; the vulnerable function is not called | plan an update |
| *in modules you require* | transitive dependency without a call | watch, does not block the release |

On the starter with no external dependencies, the output was directly
`No vulnerabilities found`. A CI that only looks at the exit code of
`govulncheck` fails at the first level; one that demands "0 at all three levels"
forces you to update dependencies you do not use.

Good practices:
- **Pin tool versions** in CI (`@v2.16.0`, not `@latest`).
- **`go.sum` always versioned.** Without it, reproducibility is a wish.
- **Reproducible build**: `-trimpath -buildvcs` and `CGO_ENABLED=0` when you can.
  The starter binary came out `statically linked` and `stripped` with the `Makefile`.
- **Minimal image**: distroless or scratch, non-root user, no shell. See
  `deployment-containers.md`.
- **Review new dependencies**: a 40 MB dependency to format
  a `time.Duration` is debt. Measure `go mod graph | wc -l` before and after.

## 9. 10-point security review (for a PR)

- [ ] Every external input validated by type, range and size.
- [ ] Every file path goes through `os.Root` (or a strict white list).
- [ ] All SQL parameterized; dynamic identifiers on a white list.
- [ ] Every HTTP client with a timeout and redirect policy.
- [ ] Server with `ReadHeaderTimeout`/`ReadTimeout`/`WriteTimeout`.
- [ ] Bodies limited with `http.MaxBytesReader`.
- [ ] HTML with `html/template`; no `template.HTML` without sanitizing.
- [ ] No `InsecureSkipVerify`, no secrets in logs, no credentials in code.
- [ ] `govulncheck` clean and `go.sum` up to date.
- [ ] `gosec` enabled in `.golangci.yml` (this skill enables it, with G104/G115
      excluded for overlapping with `errcheck` and for noise on IDs).
