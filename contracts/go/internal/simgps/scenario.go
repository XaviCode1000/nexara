package simgps

import "time"

// Scenario is one device behaviour the simulator reproduces.
type Scenario string

const (
	Normal      Scenario = "normal"
	NoNetwork   Scenario = "no-network"
	SensorError Scenario = "sensor-error"
	Resend      Scenario = "resend"
	Ping        Scenario = "ping"
	DoorOpen    Scenario = "door-open"
	Break       Scenario = "break"
)

// Scenarios lists every scenario in the order "all" distributes them.
var Scenarios = []Scenario{Normal, NoNetwork, SensorError, Resend, Ping, DoorOpen, Break}

// DefaultInterval is the device-time spacing between records when none is given.
const DefaultInterval = 30 * time.Second

const (
	errorTempCenti      int16 = 25000 // Teltonika sensor error, not 250 °C
	outOfRangeTempCenti int16 = 1200  // above the cold rule maximum
	outage                    = 2 * time.Hour
	beforeExcursion           = 10 * time.Minute
	doorOpenFor               = 3 * time.Minute
	coldBreakFor              = 30 * time.Minute
)

// Frame is one step of a device program.
type Frame struct {
	Bytes      []byte    // the frame as written on the wire
	At         time.Time // device time of the first record
	PingBefore int       // 0xFF keepalives sent before Bytes
	Resend     bool      // Bytes written a second time, byte for byte
	Reconnect  bool      // connection dropped and logged in again before Bytes
}

// Program builds the frames a device sends for one scenario. records bounds the
// steady part and interval is the device-time spacing between records.
func Program(sc Scenario, seed int64, start time.Time, records int, interval time.Duration) []Frame {
	if records < 1 {
		records = 1
	}
	if interval <= 0 {
		interval = DefaultInterval
	}
	r := NewRoute(seed)
	steady := func(from, n int, temp func(int16) int16) []Frame {
		out := make([]Frame, 0, n)
		for i := from; i < from+n; i++ {
			p := r.Point(i, start.Add(time.Duration(i)*interval))
			p.TempCenti = temp(p.TempCenti)
			out = append(out, Frame{Bytes: Packet(p.Encode()), At: p.At})
		}
		return out
	}
	keep := func(i int16) int16 { return i }
	switch sc {
	case NoNetwork:
		out := steady(0, records, keep)
		back := steady(records, max(1, int(outage/interval)), keep)
		back[0].Reconnect = true
		return append(out, back...)
	case SensorError:
		return steady(0, records, func(int16) int16 { return errorTempCenti })
	case Resend:
		return mark(steady(0, records, keep), func(f *Frame) { f.Resend = true })
	case Ping:
		return mark(steady(0, records, keep), func(f *Frame) { f.PingBefore = 2 })
	case DoorOpen:
		return excursion(r, start, interval, doorOpenFor)
	case Break:
		return excursion(r, start, interval, coldBreakFor)
	default:
		return steady(0, records, keep)
	}
}

func mark(fs []Frame, set func(*Frame)) []Frame {
	for i := range fs {
		set(&fs[i])
	}
	return fs
}

// excursion sends in-range readings, then out-of-range for the given duration,
// then in-range again. A door open 3 min stays pending; a 30 min break opens an incident.
func excursion(r Route, start time.Time, interval, outside time.Duration) []Frame {
	before, during := int(beforeExcursion/interval), int(outside/interval)
	if before < 1 {
		before = 1
	}
	if during < 1 {
		during = 1
	}
	total := before*2 + during
	out := make([]Frame, 0, total)
	for i := 0; i < total; i++ {
		p := r.Point(i, start.Add(time.Duration(i)*interval))
		if i >= before && i < before+during {
			p.TempCenti = outOfRangeTempCenti
		}
		out = append(out, Frame{Bytes: Packet(p.Encode()), At: p.At})
	}
	return out
}
