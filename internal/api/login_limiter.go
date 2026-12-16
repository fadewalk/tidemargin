package api

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	defaultLoginMaxFailures = 5
	defaultLoginWindow      = 5 * time.Minute
)

// loginLimiter is a small in-memory fixed-window counter keyed by username and
// the connecting peer. It exists to slow password guessing and LDAP brute force
// without requiring Redis or another moving part. Restarts clear it, which is
// acceptable for a single-instance review tool.
type loginLimiter struct {
	mu          sync.Mutex
	maxFailures int
	window      time.Duration
	entries     map[string]*loginAttempt
	lastPrune   time.Time
	now         func() time.Time
}

type loginAttempt struct {
	failures     int
	first        time.Time
	blockedUntil time.Time
}

func newLoginLimiter(maxFailures int, window time.Duration) *loginLimiter {
	if maxFailures <= 0 {
		maxFailures = defaultLoginMaxFailures
	}
	if window <= 0 {
		window = defaultLoginWindow
	}
	return &loginLimiter{
		maxFailures: maxFailures,
		window:      window,
		entries:     map[string]*loginAttempt{},
		now:         time.Now,
	}
}

// allow reports whether an attempt may proceed. When it may not, it returns
// how long the caller should wait before trying again.
func (l *loginLimiter) allow(key string) (time.Duration, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.pruneLocked(now)
	entry, ok := l.entries[key]
	if !ok {
		return 0, true
	}
	if now.Before(entry.blockedUntil) {
		return entry.blockedUntil.Sub(now), false
	}
	if now.Sub(entry.first) >= l.window {
		delete(l.entries, key)
	}
	return 0, true
}

func (l *loginLimiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.pruneLocked(now)
	entry, ok := l.entries[key]
	if !ok || now.Sub(entry.first) >= l.window {
		l.entries[key] = &loginAttempt{failures: 1, first: now}
		return
	}
	entry.failures++
	if entry.failures >= l.maxFailures {
		entry.blockedUntil = entry.first.Add(l.window)
	}
}

func (l *loginLimiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

func (l *loginLimiter) pruneLocked(now time.Time) {
	if now.Sub(l.lastPrune) < l.window && len(l.entries) < 4096 {
		return
	}
	l.lastPrune = now
	for key, entry := range l.entries {
		if now.Sub(entry.first) >= l.window && !now.Before(entry.blockedUntil) {
			delete(l.entries, key)
		}
	}
}

// loginThrottleKey uses RemoteAddr rather than X-Forwarded-For: the header is
// client-controlled when TideMargin is exposed directly, and trusting it would
// let an attacker pick a fresh key per request. Behind a reverse proxy every
// login shares the proxy address, which collapses the IP part to a per-account
// limit — still the useful half of the protection.
func loginThrottleKey(r *http.Request, username string) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return strings.ToLower(strings.TrimSpace(username)) + "|" + host
}
