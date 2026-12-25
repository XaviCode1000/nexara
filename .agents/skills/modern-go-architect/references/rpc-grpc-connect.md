# RPC: Connect y gRPC

> Ambas plantillas de esta skill **compilan** con Go 1.27.5: `connect-rpc/`
> se generó con `protoc 34.0` + plugins reales y se compiló contra
> `connectrpc.com/connect v1.21.1`; `grpc-go/` contra `google.golang.org/grpc v1.86.0`.

## 1. Connect vs grpc-go

| Criterio | Connect v1.21.1 | grpc-go v1.86.0 |
|---|---|---|
| Protocolos | gRPC, gRPC-Web y Connect (HTTP+JSON) en el mismo handler | gRPC y gRPC-Web (este último con proxy o wrapper) |
| Integración con `net/http` | total: es un `http.Handler` | servidor propio (`grpc.Server`), no es `http.Handler` |
| Middleware | interceptores + tu middleware HTTP | interceptores |
| Depurar con `curl` | sí | no (hace falta grpcurl) |
| Streaming alternativo (SSE, WebSocket) | disponible en el mismo servidor | fuera de su modelo |
| Ecosistema | creciente | enorme, estándar de facto en backends grandes |
| Cuándo elegirlo | APIs internas nuevas, BFF, servicios con clientes web | interop corporativa, streaming intensivo, xDS |

**Regla práctica:** si tu servicio ya vive detrás de un `http.Server` con
timeouts, métricas y middleware, Connect encaja sin fricción. Si tu organización
ya tiene service mesh con gRPC nativo y clientes en tres lenguajes, grpc-go es
la respuesta aburrida y correcta.

## 2. Generación de código (verificada)

```bash
protoc --proto_path=proto \
  --go_out=gen --go_opt=paths=source_relative \
  --connect-go_out=gen --connect-go_opt=paths=source_relative \
  proto/greet/v1/greet.proto
```

Resultado real:

```
gen/greet/v1/greet.pb.go
gen/greet/v1/greetv1connect/greet.connect.go
```

Firma generada (leída del fichero, no supuesta):

```go
func NewGreetServiceHandler(svc GreetServiceHandler, opts ...connect.HandlerOption) (string, http.Handler)
```

Reglas de la generación:
1. **Fija la versión de los plugins** (`protoc-gen-go@v1.36.12`,
   `protoc-gen-connect-go@v1.21.1`). Un plugin más nuevo que el runtime de
   protobuf produce un error de versión incompatible que confunde mucho.
2. **Versiona los `.proto` en el repo** y genera en CI; commitea el código
   generado solo si tu build lo necesita (monorepo sin paso de generación).
3. **`paths=source_relative`** mantiene el árbol predecible.

## 3. Servidor Connect

```go
path, handler := greetv1connect.NewGreetServiceHandler(
    &greetServer{log: log},
    connect.WithInterceptors(newLoggingInterceptor(log)),
)
mux.Handle(path, handler)   // convive con tus rutas REST en el mismo mux
```

Detalle que evita un bug silencioso: la aserción en tiempo de compilación

```go
var _ greetv1connect.GreetServiceHandler = (*greetServer)(nil)
```

Si el `.proto` gana un método y olvidas implementarlo, **el build falla** en
lugar de devolver `Unimplemented` en producción. Añádela siempre.

Errores de negocio con códigos canónicos:

```go
return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("name es obligatorio"))
```

Nunca devuelvas `fmt.Errorf` desde un handler RPC: pierdes el código de estado
y el cliente recibe `Unknown`.

## 4. Cliente

```go
client := greetv1connect.NewGreetServiceClient(httpClient, "http://localhost:8080")
res, err := client.Greet(ctx, connect.NewRequest(&greetv1.GreetRequest{Name: "go"}))
```

**Nunca `http.DefaultClient`**: no tiene timeout y su `Transport` es global.
Construye uno propio, igual que para cualquier cliente HTTP (ver
`security-and-supply-chain.md`).

## 5. Servidor gRPC

Ver `templates/grpc-go/main.go`. Lo que no puede faltar:

```go
hs := health.NewServer()
hs.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
healthpb.RegisterHealthServer(srv, hs)
```

Y en el apagado: marcar `NOT_SERVING` **antes** de `GracefulStop()` para que el
balanceador deje de enviar tráfico mientras drena, con un deadline que fuerce
`Stop()` si algo no suelta.

## 6. Timeouts y deadlines en RPC

- **Cliente**: `ctx, cancel := context.WithTimeout(ctx, 2*time.Second)` en cada
  llamada. Un RPC sin deadline puede quedarse colgado indefinidamente y, peor,
  propagar el bloqueo hacia arriba.
- **Servidor**: lee el deadline que llega; si tu handler necesita más que el
  deadline del cliente, estás gastando trabajo que nadie va a usar.
- **Reintentos**: reintenta solo operaciones **idempotentes**. Un `CreateOrder`
  reintentado sin clave de idempotencia crea dos pedidos.
- **Backpressure**: limita RPC concurrentes (`grpc.MaxConcurrentStreams`,
  `connect.WithInterceptors` con un semáforo, o límites en el ingress).

## 7. Errores: los códigos son el contrato

| Situación | Código | HTTP equivalente |
|---|---|---|
| Entrada inválida | `InvalidArgument` | 400 |
| No autenticado | `Unauthenticated` | 401 |
| Sin permiso | `PermissionDenied` | 403 |
| No existe | `NotFound` | 404 |
| Conflicto (unicidad, versión) | `AlreadyExists` / `Aborted` | 409 |
| Deadline superado | `DeadlineExceeded` | 504 |
| Servicio caído | `Unavailable` | 503 |
| Bug | `Internal` | 500 |

`Internal` nunca debe llevar detalles internos en el mensaje: los detalles van
al log con el `trace_id`.

## 8. `protoc` en CI (receta)

```makefile
PROTOC_VERSION   ?= 34.0
PROTOC_GEN_GO    ?= v1.36.12
PROTOC_GEN_CONN  ?= v1.21.1

.PHONY: proto
proto: ## regenera el código de los .proto
	protoc --proto_path=proto \
	  --go_out=gen --go_opt=paths=source_relative \
	  --connect-go_out=gen --connect-go_opt=paths=source_relative \
	  $$(find proto -name '*.proto')

.PHONY: proto-check
proto-check: proto ## CI: falla si el código generado no está actualizado
	@git diff --exit-code -- gen/ || { echo "código generado desactualizado: ejecuta 'make proto'"; exit 1; }
```

## 9. Checklist RPC

- [ ] Aserción `var _ XServiceHandler = (*impl)(nil)` en cada implementación.
- [ ] Deadline en todo cliente; timeout en todo servidor.
- [ ] Errores con códigos canónicos, nunca `fmt.Errorf` crudo.
- [ ] Health checking + `NOT_SERVING` antes de drenar.
- [ ] Reflexión solo donde corresponda (fuera de producción pública).
- [ ] Reintentos solo en operaciones idempotentes, con backoff y jitter.
- [ ] `proto-check` en CI para que el código generado no derive.
- [ ] TLS o mTLS en producción (aquí, o en el mesh).
