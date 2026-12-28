// Package contracts fixes the boundaries of the core. Each interface is a replacement
// point: what is behind it can change without touching what is in front.
//
// Rule: the core (this package) imports nothing outside the standard library.
// Adapters (PostgreSQL, TCP, email, maps) import the core, never the other way around.
package contracts

import (
	"context"
	"time"
)

// ---------- Ingestion ----------

// RawPacket is the bytes exactly as they arrived. They are never modified.
type RawPacket struct {
	DeviceID   int64
	Protocol   string // "codec8", "codec8e"
	Records    int    // number of records declared by the frame; this is the ACK value
	Bytes      []byte
	ReceivedAt time.Time
}

// RawStore returns nil ONLY when the packet survives a power cut.
// That is the only condition that authorizes the ACK.
type RawStore interface {
	SavePacket(ctx context.Context, p RawPacket) (id int64, err error)
}

// DeviceRegistry resolves an IMEI. ErrUnknownDevice => 0x00 reply.
// Any other error => silence and close: "I don't know" is not the same as "does not exist".
type DeviceRegistry interface {
	Lookup(ctx context.Context, imei string) (deviceID int64, err error)
}

// UnknownImeiRecorder stores one attempt for an unknown IMEI: IMEI, IP, time
// and counter only, never telemetry.
type UnknownImeiRecorder interface {
	RecordUnknown(ctx context.Context, imei, ip string, at time.Time) error
}

// ---------- Decoding ----------

// Decoder is a pure function: same bytes, same result, no network, clock or database.
// That is why it can be rewritten in another language and compared against the same captures.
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

// Record is equivalent to telemetry.record v1 (contracts/json) before adding context.
type Record struct {
	DeviceID     int64
	DeviceTime   time.Time
	Hash         [16]byte // truncated SHA-256 of the record bytes
	Lat, Lon     float64
	Satellites   int
	SpeedKmh     int
	Measurements []Measurement
}

type Measurement struct {
	Channel   string // "temperature", "humidity", "ignition"
	Slot      int    // EYE slot 1–4; 0 = data from the device itself. In MAC mode the frame does not carry the MAC
	Value     float64
	Quality   Quality
	ErrorCode string
}

// ---------- Telemetry ----------

type SaveResult struct{ New, Duplicate, Quarantined int }

// TelemetryStore stores the history and updates the current state in the same transaction.
// State only advances if DeviceTime is greater than the stored one.
type TelemetryStore interface {
	SaveRecords(ctx context.Context, packetID int64, receivedAt time.Time, rs []Record) (SaveResult, error)
}

// ---------- Permissions ----------

type Access struct {
	SessionToken []byte
	OrgID        int64
	Action       string // "asset.live", "asset.history", "export"
	AssetID      int64  // 0 = not applicable
	From, To     time.Time
}

// AssetReader is the only read gate for the API. All its methods require Access:
// there is no way to read without declaring who, what and why. The adapter writes the log
// in the same transaction; without that row the database returns 0 rows (see sql/schema.sql).
type AssetReader interface {
	Live(ctx context.Context, a Access, cursor string) (items []AssetState, next string, err error)
	History(ctx context.Context, a Access, channel string) ([]Reading, error)
}

// AssetState is what the map renders. Each reading carries its own time: there is no single "last connection".
type AssetState struct {
	AssetID  int64
	Position *Position // nil = no permission or no position; PositionWhy explains it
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
	ObservedAt time.Time // measurement time; if the device does not provide it, the record time
	Estimated  bool      // true = ObservedAt is the record time, not the measurement time
	ReceivedAt time.Time
	Freshness  Freshness
}

// ---------- Notices and map ----------

type Notice struct {
	OrgID int64
	Kind  NoticeKind
	Keys  []string // one per incident: rule + asset + sensor + episode start + kind
	Lines []string // a grouped notice may talk about several assets
}

// Notifier delivers a notice. Each key is stored with a unique constraint before grouping:
// repeating it does not produce a second delivery, even if the process restarts halfway through.
type Notifier interface {
	Send(ctx context.Context, n Notice) error
}

// MapSource describes the base map. The user interface only knows this structure.
type MapSource struct {
	StyleURL    string `json:"style_url"` // same origin as the application
	Attribution string `json:"attribution"`
	MaxZoom     int    `json:"max_zoom"`
	DataDate    string `json:"data_date"` // date of the OpenStreetMap extract
}

// Clock is injected so times can be tested; nobody else calls time.Now().
type Clock interface{ Now() time.Time }
