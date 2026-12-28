package api

import (
	"sync"
	"time"
)

// Throttling of sign-in failures (H1-12): 5 failures in 15 minutes slow further
// attempts down for that account, and 20 failures in 15 minutes from one IP slow
// the IP down across accounts. State is per process and uses the injected clock.
const (
	failWindow   = 15 * time.Minute
	accountLimit = 5
	ipLimit      = 20
)

// Limiter keeps the recent sign-in failures of accounts and IPs.
type Limiter struct {
	mu        sync.Mutex
	now       func() time.Time
	byAccount map[string][]time.Time
	byIP      map[string][]time.Time
}

func NewLimiter(now func() time.Time) *Limiter {
	return &Limiter{now: now, byAccount: map[string][]time.Time{}, byIP: map[string][]time.Time{}}
}

func prune(times []time.Time, cutoff time.Time) []time.Time {
	i := 0
	for i < len(times) && !times[i].After(cutoff) {
		i++
	}
	return times[i:]
}

func blocked(times []time.Time, cutoff time.Time, limit int, now time.Time) (bool, time.Duration) {
	times = prune(times, cutoff)
	if len(times) < limit {
		return false, 0
	}
	return true, times[len(times)-limit].Add(failWindow).Sub(now)
}

// Blocked reports whether the account or the IP must wait, and for how long.
func (l *Limiter) Blocked(account, ip string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	cutoff := now.Add(-failWindow)
	a := prune(l.byAccount[account], cutoff)
	l.byAccount[account] = a
	i := prune(l.byIP[ip], cutoff)
	l.byIP[ip] = i
	waitAccount, waitIP := time.Duration(0), time.Duration(0)
	badAccount, _ := blocked(a, cutoff, accountLimit, now)
	if badAccount {
		waitAccount = a[len(a)-accountLimit].Add(failWindow).Sub(now)
	}
	badIP, _ := blocked(i, cutoff, ipLimit, now)
	if badIP {
		waitIP = i[len(i)-ipLimit].Add(failWindow).Sub(now)
	}
	if waitIP > waitAccount {
		waitAccount = waitIP
	}
	return badAccount || badIP, waitAccount
}

// Fail records one failed sign-in for the account and the IP.
func (l *Limiter) Fail(account, ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	cutoff := now.Add(-failWindow)
	l.byAccount[account] = append(prune(l.byAccount[account], cutoff), now)
	l.byIP[ip] = append(prune(l.byIP[ip], cutoff), now)
}

// Reset forgets an account's failures after a successful sign-in.
func (l *Limiter) Reset(account string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.byAccount, account)
}
