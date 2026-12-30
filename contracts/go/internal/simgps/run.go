package simgps

import (
	"fmt"
	"sync"
	"time"
)

// Config is one simulator run.
type Config struct {
	Addr     string
	Devices  int
	Seed     int64
	Scenario string // a scenario name, or "all" to distribute Scenarios across the fleet
	Records  int
	Interval time.Duration
	Start    time.Time // device time of the first record; zero = now
	First    int       // 1-based number of the first device in the fleet; zero = 1
}

// Result reports what the devices were acknowledged.
type Result struct {
	Acked   int64
	Resent  int64
	Devices int
}

// IMEI returns the n-th IMEI (1-based) of the seeded fleet: 356307042440001...
func IMEI(n int) string { return fmt.Sprintf("35630704244%04d", n) }

// Run drives Devices simulated GPS devices until their programs finish.
func Run(cfg Config) (Result, error) {
	if cfg.Devices < 1 || cfg.Records < 1 || cfg.Interval <= 0 {
		return Result{}, fmt.Errorf("devices and records must be at least 1 and interval positive")
	}
	programs, err := resolve(cfg.Scenario, cfg.Devices)
	if err != nil {
		return Result{}, err
	}
	if cfg.Start.IsZero() {
		cfg.Start = time.Now().UTC().Truncate(time.Second)
	}
	first := cfg.First
	if first < 1 {
		first = 1
	}
	res := Result{Devices: cfg.Devices}
	errc := make(chan error, cfg.Devices)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < cfg.Devices; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			g := &GPS{Addr: cfg.Addr, IMEI: IMEI(first + i)}
			frames := Program(programs[i], cfg.Seed+int64(i), cfg.Start, cfg.Records, cfg.Interval)
			err := runDevice(g, frames)
			g.Close()
			mu.Lock()
			res.Acked += g.Acked.Load()
			res.Resent += g.Resent.Load()
			mu.Unlock()
			if err != nil {
				errc <- fmt.Errorf("device %s: %w", g.IMEI, err)
			}
		}(i)
	}
	wg.Wait()
	close(errc)
	if err := <-errc; err != nil {
		return res, err
	}
	return res, nil
}

func resolve(name string, devices int) ([]Scenario, error) {
	if name == "" || name == "all" {
		out := make([]Scenario, devices)
		for i := range out {
			out[i] = Scenarios[i%len(Scenarios)]
		}
		return out, nil
	}
	for _, sc := range Scenarios {
		if Scenario(name) == sc {
			out := make([]Scenario, devices)
			for i := range out {
				out[i] = sc
			}
			return out, nil
		}
	}
	return nil, fmt.Errorf("unknown scenario %q", name)
}

func runDevice(g *GPS, frames []Frame) error {
	for _, f := range frames {
		if f.Reconnect {
			g.Reconnect()
		}
		for i := 0; i < f.PingBefore; i++ {
			if err := g.Ping(); err != nil {
				return err
			}
		}
		if err := g.Send(f.Bytes); err != nil {
			return err
		}
		if f.Resend {
			if err := g.Send(f.Bytes); err != nil {
				return err
			}
		}
	}
	return nil
}
