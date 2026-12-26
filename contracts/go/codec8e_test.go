package contracts

import (
	"encoding/hex"
	"testing"
)

const official8E = "000000000000004A8E010000016B412CEE000100000000000000000000000000000000010005000100010100010011001D" +
	"00010010015E2C880002000B000000003544C87A000E000000001DD7E06A00000100002994"

func TestTeltonikaOfficialExample(t *testing.T) {
	b, _ := hex.DecodeString(official8E)
	n, codec, err := CheckFrame(b)
	if err != nil || n != 1 || codec != "codec8e" {
		t.Fatal(n, codec, err)
	}
	rs, err := Codec8E{}.Decode(RawPacket{Bytes: b})
	if err != nil || len(rs) != 1 || rs[0].DeviceTime.UnixMilli() != 0x16B412CEE00 {
		t.Fatal(rs, err)
	}
}

func TestSignedTemperatureAndErrors(t *testing.T) {
	for v, want := range map[uint64]struct {
		val float64
		q   Quality
	}{450: {4.5, Valid}, 0xF8D0: {-18.4, Valid}, 25000: {0, SensorError}, 25001: {0, SensorError}} {
		if m, _ := (Codec8E{}).channel(10801, v); m.Value != want.val || m.Quality != want.q || m.Slot != 2 {
			t.Errorf("%d: %+v", v, m)
		}
	}
}

func FuzzDecode(f *testing.F) {
	b, _ := hex.DecodeString(official8E)
	f.Add(b)
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) >= 15 {
			_, _, _ = CheckFrame(b)
		}
		_, _ = Codec8E{}.Decode(RawPacket{Bytes: b}) // must not panic on arbitrary bytes
	})
}
