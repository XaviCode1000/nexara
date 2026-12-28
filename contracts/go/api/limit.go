package api

import (
	"sync"
	"time"
)

// Sign-in throttling (H1-12): TryFail reserves the failure before hashing so
// concurrent requests cannot slip under the account and IP limits.
const (
	failWindow   = 15 * time.Minute
	accountLimit = 5
	ipLimit      = 20
	maxTracked   = 10000
)

// Limiter keeps the recent sign-in failures of accounts and IPs.
type Limiter struct {
	mu        sync.Mutex
	now       func() time.Time
	swept     time.Time
	byAccount map[string][]time.Time
	byIP      map[string][]time.Time
}

func NewLimiter(now func() time.Time) *Limiter {
	return &Limiter{now: now, byAccount: map[string][]time.Time{}, byIP: map[string][]time.Time{}, swept: now()}
}

func trim(m map[string][]time.Time, key string, now time.Time) []time.Time {
	times := m[key]
	i := 0
	for i < len(times) && !times[i].After(now.Add(-failWindow)) {
		i++
	}
	if times = times[i:]; len(times) == 0 {
		delete(m, key)
	} else {
		m[key] = times
	}
	return times
}

func blocked(times []time.Time, limit int, now time.Time) (bool, time.Duration) {
	if len(times) < limit {
		return false, 0
	}
	return true, times[len(times)-limit].Add(failWindow).Sub(now)
}

func (l *Limiter) TryFail(account, ip string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if now.Sub(l.swept) >= time.Minute {
		l.swept = now
		for key := range l.byAccount {
			trim(l.byAccount, key, now)
		}
		for key := range l.byIP {
			trim(l.byIP, key, now)
		}
	}
	a := trim(l.byAccount, account, now)
	if bad, wait := blocked(a, accountLimit, now); bad {
		return false, wait
	}
	i := trim(l.byIP, ip, now)
	if bad, wait := blocked(i, ipLimit, now); bad {
		return false, wait
	}
	if _, seen := l.byAccount[account]; !seen && len(l.byAccount) >= maxTracked {
		return false, failWindow
	}
	if _, seen := l.byIP[ip]; !seen && len(l.byIP) >= maxTracked {
		return false, failWindow
	}
	l.byAccount[account] = append(a, now)
	l.byIP[ip] = append(i, now)
	return true, 0
}
func dropNewest(m map[string][]time.Time, key string) {
	if times := m[key]; len(times) > 1 {
		m[key] = times[:len(times)-1]
	} else {
		delete(m, key)
	}
}
func (l *Limiter) Succeed(account, ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.byAccount, account)
	dropNewest(l.byIP, ip)
}

func (l *Limiter) Abort(account, ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	dropNewest(l.byAccount, account)
	dropNewest(l.byIP, ip)
}
