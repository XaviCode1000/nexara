package simgps_test

import (
	"context"
	"net"
	"testing"
	"time"

	"contracts"
	"contracts/internal/simgps"
)

var t0 = time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC)

const interval = 30 * time.Second

func decode(t *testing.T, frame []byte) []contracts.Record {
	t.Helper()
	rs, err := contracts.Codec8E{}.Decode(contracts.RawPacket{Records: int(frame[9]), Bytes: frame})
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

func TestRouteAndTemperatureRepeatableFromSeed(t *testing.T) {
	a, b, c := simgps.NewRoute(7), simgps.NewRoute(7), simgps.NewRoute(8)
	differs := false
	for i := 0; i < 90; i++ {
		pa, pb, pc := a.Point(i, t0), b.Point(i, t0), c.Point(i, t0)
		if pa != pb {
			t.Fatalf("step %d differs for the same seed: %+v vs %+v", i, pa, pb)
		}
		if pa.LonE7 != pc.LonE7 || pa.LatE7 != pc.LatE7 || pa.TempCenti != pc.TempCenti {
			differs = true
		}
		if pa.TempCenti < 200 || pa.TempCenti > 800 {
			t.Fatalf("step %d: temperature %d centi-degrees is outside the cold rule range", i, pa.TempCenti)
		}
	}
	if !differs {
		t.Fatal("the seed does not change route or temperature")
	}
}

func TestRecordMatchesProtocol(t *testing.T) {
	rs := decode(t, simgps.Packet(simgps.Record(t0, 450)))
	if len(rs) != 1 || rs[0].Lat != 36.7201 || rs[0].Lon != 3.1852 || !rs[0].DeviceTime.Equal(t0) {
		t.Fatalf("record: %+v", rs)
	}
	m := rs[0].Measurements[0]
	if m.Channel != "temperature" || m.Quality != contracts.Valid || m.Value != 4.5 || m.Slot != 1 {
		t.Fatalf("measurement: %+v", m)
	}
	failed := decode(t, simgps.Packet(simgps.Record(t0, 25000)))[0].Measurements[0]
	if failed.Quality != contracts.SensorError || failed.ErrorCode != "25000" || failed.Value != 0 {
		t.Fatalf("sensor error reading: %+v", failed)
	}
}

func TestScenarios(t *testing.T) {
	for _, sc := range simgps.Scenarios {
		t.Run(string(sc), func(t *testing.T) {
			frames := simgps.Program(sc, 3, t0, 4, interval)
			if len(frames) == 0 {
				t.Fatal("no frames")
			}
			var prev time.Time
			outside, firstOut, firstInAfter := []time.Time{}, time.Time{}, time.Time{}
			for _, f := range frames {
				rs := decode(t, f.Bytes)
				if len(rs) != 1 {
					t.Fatalf("frame carries %d records, want 1", len(rs))
				}
				at, temp := rs[0].DeviceTime, rs[0].Measurements[0]
				if !prev.IsZero() && !at.After(prev) {
					t.Fatalf("device time went backwards: %v then %v", prev, at)
				}
				prev = at
				out := temp.Quality == contracts.SensorError || temp.Value > 8
				if out {
					outside = append(outside, at)
					if firstOut.IsZero() {
						firstOut = at
					}
				} else if len(outside) > 0 && firstInAfter.IsZero() {
					firstInAfter = at
				}
			}
			switch sc {
			case simgps.Normal:
				if len(outside) != 0 {
					t.Fatalf("normal has %d readings outside the range", len(outside))
				}
			case simgps.SensorError:
				for _, f := range frames {
					if m := decode(t, f.Bytes)[0].Measurements[0]; m.Quality != contracts.SensorError || m.ErrorCode != "25000" {
						t.Fatalf("reading is not the sensor error: %+v", m)
					}
				}
			case simgps.Resend:
				for i, f := range frames {
					if !f.Resend {
						t.Fatalf("frame %d is not resent", i)
					}
				}
			case simgps.Ping:
				for i, f := range frames {
					if f.PingBefore == 0 {
						t.Fatalf("frame %d is sent without a ping", i)
					}
				}
			case simgps.NoNetwork:
				reconnects, span := 0, frames[len(frames)-1].At.Sub(frames[0].At)
				for _, f := range frames {
					if f.Reconnect {
						reconnects++
					}
				}
				if reconnects != 1 || span < 2*time.Hour {
					t.Fatalf("reconnects %d, device time span %v", reconnects, span)
				}
			case simgps.DoorOpen:
				if span := firstInAfter.Sub(firstOut); span != 3*time.Minute {
					t.Fatalf("door open lasted %v, want 3 min", span)
				}
			case simgps.Break:
				if span := firstInAfter.Sub(firstOut); span != 30*time.Minute {
					t.Fatalf("break lasted %v, want 30 min", span)
				}
			}
		})
	}
}

type registry struct{}

func (registry) Lookup(context.Context, string) (int64, error) { return 1, nil }

type captureRegistry struct{ imei chan string }

func (r captureRegistry) Lookup(_ context.Context, imei string) (int64, error) {
	select {
	case r.imei <- imei:
	default:
	}
	return 1, nil
}

type raw struct{}

func (raw) SavePacket(context.Context, contracts.RawPacket) (int64, error) { return 1, nil }

type clock struct{}

func (clock) Now() time.Time { return time.Now().UTC() }

func startIngest(t *testing.T) string {
	t.Helper()
	return startIngestWith(t, registry{})
}

func startIngestWith(t *testing.T, reg contracts.DeviceRegistry) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	in := contracts.Ingest{Devices: reg, Raw: raw{}, Clock: clock{}, MaxFrame: 1300,
		SaveFor: 5 * time.Second, Idle: 360 * time.Second}
	ctx, stop := context.WithCancel(context.Background())
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go in.Handle(ctx, c)
		}
	}()
	t.Cleanup(func() { stop(); _ = l.Close() })
	return l.Addr().String()
}

func acknowledged(devices int, seed int64, records int) (n int64) {
	for i := 0; i < devices; i++ {
		sc := simgps.Scenarios[i%len(simgps.Scenarios)]
		for _, f := range simgps.Program(sc, seed+int64(i), t0, records, interval) {
			n++
			if f.Resend {
				n++ // the server acknowledges the repeated bytes too
			}
		}
	}
	return n
}

func TestRunAcknowledgesEveryFrame(t *testing.T) {
	addr := startIngest(t)
	res, err := simgps.Run(simgps.Config{Addr: addr, Devices: 7, Seed: 5, Scenario: "all", Records: 3, Interval: interval, Start: t0})
	if err != nil {
		t.Fatal(err)
	}
	want := acknowledged(7, 5, 3)
	if res.Acked != want || res.Devices != 7 {
		t.Fatalf("acknowledged %d of %d frames, devices %d", res.Acked, want, res.Devices)
	}
}

func TestRunRejectsUnknownScenario(t *testing.T) {
	if _, err := simgps.Run(simgps.Config{Addr: "127.0.0.1:1", Devices: 1, Scenario: "nope", Records: 1, Interval: interval}); err == nil {
		t.Fatal("an unknown scenario was accepted")
	}
}

func TestRunFirstDeviceUsesThatImei(t *testing.T) {
	reg := captureRegistry{imei: make(chan string, 1)}
	addr := startIngestWith(t, reg)
	if _, err := simgps.Run(simgps.Config{Addr: addr, Devices: 1, First: 6, Seed: 5, Scenario: "normal", Records: 1, Interval: interval, Start: t0}); err != nil {
		t.Fatal(err)
	}
	if got := <-reg.imei; got != simgps.IMEI(6) {
		t.Fatalf("logged in as %s, want %s", got, simgps.IMEI(6))
	}
}
