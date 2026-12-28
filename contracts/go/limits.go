package contracts

import (
	"net"
	"sync"
)

// ConnectionLimits caps live connections, total and per client IP. The accept
// loop acquires a slot before serving a connection and releases it when the
// handler returns.
type ConnectionLimits struct {
	maxTotal int
	maxPerIP int
	mu       sync.Mutex
	total    int
	perIP    map[string]int
}

// NewConnectionLimits returns limits with a total cap and a per-IP cap.
func NewConnectionLimits(maxTotal, maxPerIP int) *ConnectionLimits {
	return &ConnectionLimits{maxTotal: maxTotal, maxPerIP: maxPerIP, perIP: map[string]int{}}
}

// Acquire takes a slot for ip, or reports false when a cap is already full.
func (l *ConnectionLimits) Acquire(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.total >= l.maxTotal {
		return false
	}
	if l.perIP[ip] >= l.maxPerIP {
		return false
	}
	l.total++
	l.perIP[ip]++
	return true
}

// Release frees the slot taken for ip.
func (l *ConnectionLimits) Release(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.total > 0 {
		l.total--
	}
	if l.perIP[ip] <= 1 {
		delete(l.perIP, ip)
		return
	}
	l.perIP[ip]--
}

// RemoteIP returns the client IP of addr without its port.
func RemoteIP(addr net.Addr) string {
	if addr == nil {
		return ""
	}
	if tcp, ok := addr.(*net.TCPAddr); ok {
		return tcp.IP.String()
	}
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		return addr.String()
	}
	return host
}
