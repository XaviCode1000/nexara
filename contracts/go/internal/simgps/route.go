package simgps

import (
	"math"
	"time"
)

// Route is the repeatable path and temperature of one simulated device.
// It is a pure function of the seed and the step: no clock, no random source.
type Route uint64

// NewRoute returns the route of one device from a seed.
func NewRoute(seed int64) Route { return Route(uint64(seed)) }

func (r Route) mix(i int) uint64 {
	x := uint64(r) ^ uint64(i+1)*0x9E3779B97F4A7C15
	x = (x ^ (x >> 30)) * 0xBF58476D1CE4E5B9
	x = (x ^ (x >> 27)) * 0x94D049BB133111EB
	return x ^ (x >> 31)
}

// Point returns step i: a position on a closed loop around a seeded centre and
// a temperature between 4 and 7 °C, inside the cold rule.
func (r Route) Point(i int, at time.Time) Point {
	lon, lat := r.center()
	angle := 2 * math.Pi * float64(i%360) / 360
	return Point{
		At:        at,
		LonE7:     lon + int32(routeRadiusE7*math.Cos(angle)),
		LatE7:     lat + int32(routeRadiusE7*math.Sin(angle)),
		TempCenti: r.TempCenti(i),
	}
}

// TempCenti returns the temperature at step i in centi-degrees.
func (r Route) TempCenti(i int) int16 {
	base := int16(500 + r.mix(1)%101) // 5.0 to 6.0 °C
	swing := int16(math.Round(100 * math.Sin(2*math.Pi*float64(i%720)/720)))
	return base + swing
}

func (r Route) center() (lonE7, latE7 int32) {
	x := r.mix(0)
	return 30000000 + int32(x%100)*10000, 367000000 + int32((x>>32)%100)*10000
}

const routeRadiusE7 = 50000 // about 500 m
