// Package contratos fija las fronteras del núcleo. Cada interfaz es un punto de
// reemplazo: se puede cambiar lo que hay detrás sin tocar lo que hay delante.
//
// Regla: el núcleo (este paquete) no importa nada fuera de la librería estándar.
// Los adaptadores (PostgreSQL, TCP, correo, mapas) importan el núcleo, nunca al revés.
package contratos

import (
	"context"
	"time"
)

// ---------- Ingestión ----------

// RawPacket son los bytes tal como llegaron. No se modifican nunca.
type RawPacket struct {
	DeviceID   int64
	Protocol   string // "codec8", "codec8e"
	Records    int    // nº de registros que declara la trama; es el valor del ACK
	Bytes      []byte
	ReceivedAt time.Time
}

// RawStore devuelve nil SOLO cuando el paquete sobrevive a un corte de luz.
// Es la única condición que autoriza el ACK.
type RawStore interface {
	SavePacket(ctx context.Context, p RawPacket) (id int64, err error)
}

// DeviceRegistry resuelve un IMEI. ErrUnknownDevice => respuesta 0x00.
// Cualquier otro error => silencio y cierre: "no sé" no es lo mismo que "no existe".
type DeviceRegistry interface {
	Lookup(ctx context.Context, imei string) (deviceID int64, err error)
}

// ---------- Decodificación ----------

// Decoder es una función pura: mismos bytes, mismo resultado, sin red, reloj ni base.
// Por eso se puede reescribir en otro lenguaje y comparar con las mismas capturas.
type Decoder interface {
	Version() string
	Decode(p RawPacket) ([]Record, error)
}

type Quality string

const (
	Valid       Quality = "valid"
	SensorError Quality = "sensor_error"
	OutOfRange  Quality = "out_of_range"
)

// Record equivale a telemetry.record v1 (contratos/json) antes de añadir contexto.
type Record struct {
	DeviceID     int64
	DeviceTime   time.Time
	Hash         [16]byte // SHA-256 truncado de los bytes del registro
	Lat, Lon     float64
	Satellites   int
	SpeedKmh     int
	Measurements []Measurement
}

type Measurement struct {
	Channel   string // "temperature", "humidity", "ignition"
	Slot      int    // ranura EYE 1–4; 0 = dato del propio equipo. En modo MAC la trama no lleva la MAC
	Value     float64
	Quality   Quality
	ErrorCode string
}

// ---------- Telemetría ----------

type SaveResult struct{ New, Duplicate, Quarantined int }

// TelemetryStore guarda el histórico y actualiza el estado actual en la misma transacción.
// El estado solo avanza si DeviceTime es mayor que la guardada.
type TelemetryStore interface {
	SaveRecords(ctx context.Context, packetID int64, receivedAt time.Time, rs []Record) (SaveResult, error)
}

// ---------- Permisos ----------

type Access struct {
	SessionToken []byte
	OrgID        int64
	Action       string // "asset.live", "asset.history", "export"
	AssetID      int64  // 0 = no aplica
	From, To     time.Time
}

// AssetReader es la única puerta de lectura para la API. Todos sus métodos exigen Access:
// no existe forma de leer sin declarar quién, qué y para qué. El adaptador escribe el diario
// en la misma transacción; sin esa fila la base devuelve 0 filas (ver sql/esquema.sql).
type AssetReader interface {
	Live(ctx context.Context, a Access, cursor string) (items []AssetState, next string, err error)
	History(ctx context.Context, a Access, channel string) ([]Reading, error)
}

// AssetState es lo que pinta el mapa. Cada lectura lleva su propia hora: no hay "última conexión" única.
type AssetState struct {
	AssetID  int64
	Position *Position // nil = sin permiso o sin posición; PositionWhy lo explica
	// "", "no_permission", "no_fix", "never_received"
	PositionWhy string
	Readings    []Reading
}

type Position struct {
	Lat, Lon   float64
	ObservedAt time.Time
	ReceivedAt time.Time
	Freshness  Freshness
}

type Reading struct {
	Channel    string
	SensorID   int64
	Value      float64
	Quality    Quality
	ObservedAt time.Time // hora de la medición; si el equipo no la da, la del registro
	Estimated  bool      // true = ObservedAt es la hora del registro, no la de la medición
	ReceivedAt time.Time
	Freshness  Freshness
}

// ---------- Avisos y mapa ----------

type Notice struct {
	OrgID int64
	Kind  NoticeKind
	Keys  []string // una por incidente: regla + activo + sensor + inicio del episodio + tipo
	Lines []string // un aviso agrupado puede hablar de varios activos
}

// Notifier entrega un aviso. Cada clave se guarda con restricción única antes de agrupar:
// repetirla no produce un segundo envío, aunque el proceso se reinicie a medias.
type Notifier interface {
	Send(ctx context.Context, n Notice) error
}

// MapSource describe el mapa base. La interfaz de usuario solo conoce esta estructura.
type MapSource struct {
	StyleURL    string `json:"style_url"` // mismo origen que la aplicación
	Attribution string `json:"attribution"`
	MaxZoom     int    `json:"max_zoom"`
	DataDate    string `json:"data_date"` // fecha de la extracción de OpenStreetMap
}

// Clock se inyecta para poder probar horas; nadie más llama a time.Now().
type Clock interface{ Now() time.Time }
