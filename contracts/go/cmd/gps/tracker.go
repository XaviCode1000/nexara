package main

import (
	"encoding/binary"
	"net"
	"sync"
	"time"

	"contracts"
)

// tracker keeps the live connections and enforces CC-8: when the same IMEI
// connects again, the new connection wins and the old one is closed. Every
// takeover is recorded; if an IMEI alternates repeatedly it alerts
// (possible clone). The IMEI is learned by peeking at the handshake bytes as
// they pass through Read; the byte stream itself is never modified.
type tracker struct {
	mu         sync.Mutex
	byIMEI     map[string]*trackedConn
	live       map[*trackedConn]struct{}
	takeovers  map[string][]time.Time
	onTakeover func(imei string)
	onAlert    func(imei string)
}

func newTracker(onTakeover, onAlert func(string)) *tracker {
	return &tracker{
		byIMEI:     map[string]*trackedConn{},
		live:       map[*trackedConn]struct{}{},
		takeovers:  map[string][]time.Time{},
		onTakeover: onTakeover,
		onAlert:    onAlert,
	}
}

func (t *tracker) wrap(c net.Conn) net.Conn {
	tc := &trackedConn{Conn: c, tr: t}
	t.mu.Lock()
	t.live[tc] = struct{}{}
	t.mu.Unlock()
	return tc
}

// register records c as the live connection for imei and closes the previous
// one, if any. It is called from c's own Read goroutine once the handshake
// has been peeked; the old connection is closed after unlocking.
func (t *tracker) register(imei string, c *trackedConn) {
	t.mu.Lock()
	c.imei = imei
	old := t.byIMEI[imei]
	t.byIMEI[imei] = c
	takeover := old != nil && old != c
	alert := false
	if takeover {
		now := time.Now()
		cutoff := now.Add(-time.Minute)
		kept := t.takeovers[imei][:0]
		for _, ts := range t.takeovers[imei] {
			if ts.After(cutoff) {
				kept = append(kept, ts)
			}
		}
		t.takeovers[imei] = append(kept, now)
		if len(t.takeovers[imei]) >= 3 {
			alert = true
			delete(t.takeovers, imei)
		}
	}
	t.mu.Unlock()

	if takeover {
		_ = old.Close()
		if t.onTakeover != nil {
			t.onTakeover(imei)
		}
		if alert && t.onAlert != nil {
			t.onAlert(imei)
		}
	}
}

func (t *tracker) unregister(c *trackedConn) {
	t.mu.Lock()
	if c.imei != "" && t.byIMEI[c.imei] == c {
		delete(t.byIMEI, c.imei)
	}
	delete(t.live, c)
	t.mu.Unlock()
}

// closeAll closes every live connection (used at shutdown, after the drain).
func (t *tracker) closeAll() {
	t.mu.Lock()
	conns := make([]*trackedConn, 0, len(t.live))
	for c := range t.live {
		conns = append(conns, c)
	}
	t.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
}

type trackedConn struct {
	net.Conn
	tr   *tracker
	peek []byte // handshake bytes seen so far (Read goroutine only)
	done bool   // handshake already classified (Read goroutine only)
	imei string // guarded by tr.mu
}

func (c *trackedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.observe(p[:n])
	}
	return n, err
}

func (c *trackedConn) Close() error {
	c.tr.unregister(c)
	return c.Conn.Close()
}

// observe peeks at the Teltonika handshake: 2-byte length plus 15 IMEI
// digits. Anything else is left alone (the handler rejects it downstream).
func (c *trackedConn) observe(b []byte) {
	if c.done {
		return
	}
	c.peek = append(c.peek, b...)
	if len(c.peek) < 2 {
		return
	}
	if binary.BigEndian.Uint16(c.peek) != 15 {
		c.done = true
		return
	}
	if len(c.peek) < 17 {
		return
	}
	imei := string(c.peek[2:17])
	c.peek = nil
	c.done = true
	// The handler validates the same way and rejects anything else; checking
	// here keeps garbage out of the takeover table and the clone alerts.
	if !contracts.ValidImei(imei) {
		return
	}
	c.tr.register(imei, c)
}
