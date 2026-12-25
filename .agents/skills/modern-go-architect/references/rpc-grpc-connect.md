# RPC: Connect and gRPC

> Both templates in this skill **compile** with Go 1.27.5: `connect-rpc/`
> was generated with `protoc 34.0` + real plugins and compiled against
> `connectrpc.com/connect v1.21.1`; `grpc-go/` against `google.golang.org/grpc v1.86.0`.

## 1. Connect vs grpc-go

| Criterion | Connect v1.21.1 | grpc-go v1.86.0 |
|---|---|---|
| Protocols | gRPC, gRPC-Web and Connect (HTTP+JSON) in the same handler | gRPC and gRPC-Web (the latter with a proxy or wrapper) |
| Integration with `net/http` | full: it is an `http.Handler` | own server (`grpc.Server`), not an `http.Handler` |
| Middleware | interceptors + your HTTP middleware | interceptors |
| Debug with `curl` | yes | no (grpcurl required) |
| Alternative streaming (SSE, WebSocket) | available in the same server | outside its model |
| Ecosystem | growing | huge, de facto standard in large backends |
| When to choose it | new internal APIs, BFF, services with web clients | corporate interop, intensive streaming, xDS |

**Practical rule:** if your service already lives behind an `http.Server` with
timeouts, metrics and middleware, Connect fits without friction. If your organization
already has a service mesh with native gRPC and clients in three languages, grpc-go is
the boring and correct answer.

## 2. Code generation (verified)

```bash
protoc --proto_path=proto \
  --go_out=gen --go_opt=paths=source_relative \
  --connect-go_out=gen --connect-go_opt=paths=source_relative \
  proto/greet/v1/greet.proto
```

Real result:

```
gen/greet/v1/greet.pb.go
gen/greet/v1/greetv1connect/greet.connect.go
```

Generated signature (read from the file, not assumed):

```go
func NewGreetServiceHandler(svc GreetServiceHandler, opts ...connect.HandlerOption) (string, http.Handler)
```

Generation rules:
1. **Pin the plugin version** (`protoc-gen-go@v1.36.12`,
   `protoc-gen-connect-go@v1.21.1`). A plugin newer than the protobuf
   runtime produces a very confusing incompatible version error.
2. **Version the `.proto` files in the repo** and generate in CI; commit the generated
   code only if your build needs it (monorepo without a generation step).
3. **`paths=source_relative`** keeps the tree predictable.

## 3. Connect server

```go
path, handler := greetv1connect.NewGreetServiceHandler(
    &greetServer{log: log},
    connect.WithInterceptors(newLoggingInterceptor(log)),
)
mux.Handle(path, handler)   // coexists with your REST routes in the same mux
```

A detail that prevents a silent bug: the compile-time assertion

```go
var _ greetv1connect.GreetServiceHandler = (*greetServer)(nil)
```

If the `.proto` gains a method and you forget to implement it, **the build fails**
instead of returning `Unimplemented` in production. Always add it.

Business errors with canonical codes:

```go
return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("name is required"))
```

Never return `fmt.Errorf` from an RPC handler: you lose the status code
and the client receives `Unknown`.

## 4. Client

```go
client := greetv1connect.NewGreetServiceClient(httpClient, "http://localhost:8080")
res, err := client.Greet(ctx, connect.NewRequest(&greetv1.GreetRequest{Name: "go"}))
```

**Never `http.DefaultClient`**: it has no timeout and its `Transport` is global.
Build your own, just like for any HTTP client (see
`security-and-supply-chain.md`).

## 5. gRPC server

See `templates/grpc-go/main.go`. What must not be missing:

```go
hs := health.NewServer()
hs.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
healthpb.RegisterHealthServer(srv, hs)
```

And on shutdown: mark `NOT_SERVING` **before** `GracefulStop()` so the
load balancer stops sending traffic while draining, with a deadline that forces
`Stop()` if something does not let go.

## 6. Timeouts and deadlines in RPC

- **Client**: `ctx, cancel := context.WithTimeout(ctx, 2*time.Second)` on every
  call. An RPC without a deadline can hang indefinitely and, worse,
  propagate the block upward.
- **Server**: read the incoming deadline; if your handler needs more than the
  client's deadline, you are spending work nobody will use.
- **Retries**: retry only **idempotent** operations. A `CreateOrder`
  retried without an idempotency key creates two orders.
- **Backpressure**: limit concurrent RPCs (`grpc.MaxConcurrentStreams`,
  `connect.WithInterceptors` with a semaphore, or ingress limits).

## 7. Errors: codes are the contract

| Situation | Code | HTTP equivalent |
|---|---|---|
| Invalid input | `InvalidArgument` | 400 |
| Not authenticated | `Unauthenticated` | 401 |
| No permission | `PermissionDenied` | 403 |
| Does not exist | `NotFound` | 404 |
| Conflict (uniqueness, version) | `AlreadyExists` / `Aborted` | 409 |
| Deadline exceeded | `DeadlineExceeded` | 504 |
| Service down | `Unavailable` | 503 |
| Bug | `Internal` | 500 |

`Internal` must never carry internal details in the message: details go
to the log with the `trace_id`.

## 8. `protoc` in CI (recipe)

```makefile
PROTOC_VERSION   ?= 34.0
PROTOC_GEN_GO    ?= v1.36.12
PROTOC_GEN_CONN  ?= v1.21.1

.PHONY: proto
proto: ## regenerates the code from the .proto files
	protoc --proto_path=proto \
	  --go_out=gen --go_opt=paths=source_relative \
	  --connect-go_out=gen --connect-go_opt=paths=source_relative \
	  $$(find proto -name '*.proto')

.PHONY: proto-check
proto-check: proto ## CI: fails if generated code is out of date
	@git diff --exit-code -- gen/ || { echo "generated code out of date: run 'make proto'"; exit 1; }
```

## 9. RPC checklist

- [ ] Assertion `var _ XServiceHandler = (*impl)(nil)` in every implementation.
- [ ] Deadline on every client; timeout on every server.
- [ ] Errors with canonical codes, never raw `fmt.Errorf`.
- [ ] Health checking + `NOT_SERVING` before draining.
- [ ] Reflection only where appropriate (outside public production).
- [ ] Retries only on idempotent operations, with backoff and jitter.
- [ ] `proto-check` in CI so generated code does not drift.
- [ ] TLS or mTLS in production (here, or in the mesh).
