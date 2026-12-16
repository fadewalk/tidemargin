package api

import (
	"net/http"
	"testing"
	"time"
)

func httpRequestWithRemote(remote string) (*http.Request, error) {
	req, err := http.NewRequest(http.MethodPost, "/api/auth/login", nil)
	if err != nil {
		return nil, err
	}
	req.RemoteAddr = remote
	return req, nil
}

func TestLoginLimiterWindowResetAndExpiry(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	limiter := newLoginLimiter(3, time.Minute)
	limiter.now = func() time.Time { return now }

	if _, ok := limiter.allow("alice|10.0.0.1"); !ok {
		t.Fatal("fresh key should be allowed")
	}
	for i := 0; i < 3; i++ {
		limiter.fail("alice|10.0.0.1")
	}
	retry, ok := limiter.allow("alice|10.0.0.1")
	if ok || retry <= 0 || retry > time.Minute {
		t.Fatalf("after max failures allow = %v, retry = %v", ok, retry)
	}
	if _, ok := limiter.allow("bob|10.0.0.1"); !ok {
		t.Fatal("another key must not be blocked")
	}

	now = now.Add(40 * time.Second)
	if retry, ok := limiter.allow("alice|10.0.0.1"); ok || retry > 20*time.Second {
		t.Fatalf("mid-window retry = %v, ok = %v", retry, ok)
	}

	now = now.Add(21 * time.Second)
	if _, ok := limiter.allow("alice|10.0.0.1"); !ok {
		t.Fatal("expired block should allow attempts again")
	}
	limiter.fail("alice|10.0.0.1")
	limiter.reset("alice|10.0.0.1")
	limiter.fail("alice|10.0.0.1")
	limiter.fail("alice|10.0.0.1")
	if _, ok := limiter.allow("alice|10.0.0.1"); !ok {
		t.Fatal("reset must clear failures")
	}
	limiter.fail("alice|10.0.0.1")
	if _, ok := limiter.allow("alice|10.0.0.1"); ok {
		t.Fatal("third failure in new window should block")
	}
}

func TestLoginThrottleKeyIgnoresForwardedFor(t *testing.T) {
	req, _ := httpRequestWithRemote("203.0.113.9:51111")
	req.Header.Set("X-Forwarded-For", "198.51.100.77")
	key := loginThrottleKey(req, "  Admin ")
	if key != "admin|203.0.113.9" {
		t.Fatalf("throttle key = %q", key)
	}
}
