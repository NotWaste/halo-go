package admin

import (
	"sync"
	"testing"
	"time"
)

func TestLoginGuardConcurrentReservation(t *testing.T) {
	g := &loginGuard{hits: map[string][]time.Time{}}
	var wg sync.WaitGroup
	var mu sync.Mutex
	allowed := 0
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if g.reserve("root", "1.2.3.4") {
				mu.Lock()
				allowed++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if allowed != loginMaxFails {
		t.Fatalf("allowed %d concurrent attempts, want %d", allowed, loginMaxFails)
	}
	g.release("root", "1.2.3.4")
	if !g.reserve("root", "1.2.3.4") {
		t.Fatal("release did not reset the account")
	}
}

func TestSessionsRotateOnce(t *testing.T) {
	s := newSessions()
	p, _ := s.issue(1)
	if _, ok, _ := s.rotate(p.RefreshToken, true); !ok {
		t.Fatal("first rotate failed")
	}
	if _, ok, _ := s.rotate(p.RefreshToken, true); ok {
		t.Fatal("refresh token reused")
	}
	if _, ok := s.user(p.AccessToken); ok {
		t.Fatal("old access token still valid")
	}
	q, _ := s.issue(1)
	s.revokeUser(1)
	if _, ok := s.user(q.AccessToken); ok {
		t.Fatal("revoked token valid")
	}
}

func TestLoginSuccessDoesNotConsumeIPQuota(t *testing.T) {
	g := &loginGuard{hits: map[string][]time.Time{}}
	for i := 0; i < 3*loginMaxIP; i++ {
		if !g.reserve("root", "10.0.0.1") {
			t.Fatalf("successful login %d blocked", i)
		}
		g.release("root", "10.0.0.1")
	}
}

func TestAcceptsGzip(t *testing.T) {
	for h, want := range map[string]bool{"gzip, deflate, br": true, "gzip;q=0": false, "br": false, "*": true, "gzip;q=0.5": true, "": false} {
		if got := acceptsGzip(h); got != want {
			t.Errorf("acceptsGzip(%q)=%v", h, got)
		}
	}
}

func TestClientKey(t *testing.T) {
	for in, want := range map[string]string{
		"1.2.3.4": "1.2.3.4", "2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64", "::ffff:1.2.3.4": "1.2.3.4",
	} {
		if got := ClientKey(in); got != want {
			t.Errorf("ClientKey(%q)=%q want %q", in, got, want)
		}
	}
}
