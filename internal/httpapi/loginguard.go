// internal/httpapi/loginguard.go
package httpapi

import (
	"strings"
	"sync"
	"time"
)

const (
	ipWindow      = 60 * time.Second
	ipMaxFailures = 5
	ipBlockFor    = 15 * time.Minute
	acctThreshold = 5 // consecutive failures before the first lock
	acctBaseLock  = time.Second
	acctMaxLock   = 15 * time.Minute
)

type BlockedIP struct {
	IP    string    `json:"ip"`
	Until time.Time `json:"until"`
}

type LockedAccount struct {
	Username string    `json:"username"`
	Until    time.Time `json:"until"`
}

type ipState struct {
	failures     []time.Time
	blockedUntil time.Time
}

type acctState struct {
	consecutive int
	lockedUntil time.Time
}

// LoginGuard is the in-memory brute-force gate for /api/auth/login: a sliding
// per-IP failure window with a hard block, and per-account exponential backoff
// that IP rotation cannot dodge. State resets on process restart by design.
type LoginGuard struct {
	mu       sync.Mutex
	now      func() time.Time
	ips      map[string]*ipState
	accounts map[string]*acctState
}

func NewLoginGuard(now func() time.Time) *LoginGuard {
	if now == nil {
		now = time.Now
	}
	return &LoginGuard{now: now, ips: map[string]*ipState{}, accounts: map[string]*acctState{}}
}

func normalizeAccount(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

// CheckIP reports whether ip is currently blocked and for how much longer.
func (g *LoginGuard) CheckIP(ip string) (bool, time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.prune()
	s := g.ips[ip]
	if s == nil {
		return false, 0
	}
	if remaining := s.blockedUntil.Sub(g.now()); remaining > 0 {
		return true, remaining
	}
	return false, 0
}

// CheckAccount reports whether the account is locked and for how much longer.
func (g *LoginGuard) CheckAccount(username string) (bool, time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.prune()
	s := g.accounts[normalizeAccount(username)]
	if s == nil {
		return false, 0
	}
	if remaining := s.lockedUntil.Sub(g.now()); remaining > 0 {
		return true, remaining
	}
	return false, 0
}

func (g *LoginGuard) RecordFailure(ip, username string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()

	is := g.ips[ip]
	if is == nil {
		is = &ipState{}
		g.ips[ip] = is
	}
	kept := is.failures[:0]
	for _, t := range is.failures {
		if now.Sub(t) < ipWindow {
			kept = append(kept, t)
		}
	}
	is.failures = append(kept, now)
	if len(is.failures) >= ipMaxFailures {
		is.blockedUntil = now.Add(ipBlockFor)
		is.failures = nil
	}

	as := g.accounts[normalizeAccount(username)]
	if as == nil {
		as = &acctState{}
		g.accounts[normalizeAccount(username)] = as
	}
	as.consecutive++
	if as.consecutive >= acctThreshold {
		lock := acctBaseLock << (as.consecutive - acctThreshold)
		if lock > acctMaxLock || lock <= 0 {
			lock = acctMaxLock
		}
		as.lockedUntil = now.Add(lock)
	}
}

func (g *LoginGuard) RecordSuccess(username string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.accounts, normalizeAccount(username))
}

// Snapshot returns the currently active blocks for the admin view.
func (g *LoginGuard) Snapshot() ([]BlockedIP, []LockedAccount) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.prune()
	now := g.now()
	ips := []BlockedIP{}
	for ip, s := range g.ips {
		if s.blockedUntil.After(now) {
			ips = append(ips, BlockedIP{IP: ip, Until: s.blockedUntil})
		}
	}
	accounts := []LockedAccount{}
	for name, s := range g.accounts {
		if s.lockedUntil.After(now) {
			accounts = append(accounts, LockedAccount{Username: name, Until: s.lockedUntil})
		}
	}
	return ips, accounts
}

// prune drops stale entries so the maps cannot grow unbounded. Caller holds mu.
func (g *LoginGuard) prune() {
	now := g.now()
	for ip, s := range g.ips {
		kept := s.failures[:0]
		for _, t := range s.failures {
			if now.Sub(t) < ipWindow {
				kept = append(kept, t)
			}
		}
		s.failures = kept
		if len(s.failures) == 0 && !s.blockedUntil.After(now) {
			delete(g.ips, ip)
		}
	}
	for name, s := range g.accounts {
		// Consecutive counters persist until success or lock expiry well past.
		if !s.lockedUntil.After(now) && s.consecutive >= acctThreshold &&
			now.Sub(s.lockedUntil) > time.Hour {
			delete(g.accounts, name)
		}
	}
}
