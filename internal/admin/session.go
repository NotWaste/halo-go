package admin

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

const (
	accessTTL   = 24 * time.Hour
	refreshTTL  = 30 * 24 * time.Hour
	maxSessions = 200
)

// sessions keeps opaque admin tokens in memory; a restart simply requires logging in again.
type sessions struct {
	mu      sync.Mutex
	access  map[string]session
	refresh map[string]session
}

type session struct {
	userID  int32
	expires time.Time
	pair    string // the other token of the pair
}

type tokenPair struct {
	AccessToken  string `json:"access_token"`
	ExpiredIn    int    `json:"expired_in"`
	RefreshToken string `json:"refresh_token"`
}

func newSessions() *sessions {
	return &sessions{access: map[string]session{}, refresh: map[string]session{}}
}

func randomToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *sessions) issue(userID int32) (tokenPair, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.issueLocked(userID)
}

func (s *sessions) issueLocked(userID int32) (tokenPair, error) {
	at, err := randomToken()
	if err != nil {
		return tokenPair{}, err
	}
	rt, err := randomToken()
	if err != nil {
		return tokenPair{}, err
	}
	now := time.Now()
	if len(s.refresh) >= maxSessions {
		s.sweepLocked(now)
		for len(s.refresh) >= maxSessions { // evict the session that expires first
			var oldest string
			for k, v := range s.refresh {
				if oldest == "" || v.expires.Before(s.refresh[oldest].expires) {
					oldest = k
				}
			}
			delete(s.access, s.refresh[oldest].pair)
			delete(s.refresh, oldest)
		}
	}
	s.access[at] = session{userID: userID, expires: now.Add(accessTTL), pair: rt}
	s.refresh[rt] = session{userID: userID, expires: now.Add(refreshTTL), pair: at}
	return tokenPair{AccessToken: at, ExpiredIn: int(accessTTL.Seconds()), RefreshToken: rt}, nil
}

func (s *sessions) sweepLocked(now time.Time) {
	for k, v := range s.access {
		if now.After(v.expires) {
			delete(s.access, k)
		}
	}
	for k, v := range s.refresh {
		if now.After(v.expires) {
			delete(s.refresh, k)
		}
	}
}

func (s *sessions) user(access string) (int32, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.access[access]
	if !ok || time.Now().After(v.expires) {
		return 0, false
	}
	return v.userID, true
}

// refreshOwner returns the user of a live refresh token without consuming it.
func (s *sessions) refreshOwner(refresh string) (int32, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.refresh[refresh]
	return v.userID, ok && time.Now().Before(v.expires)
}

// rotate consumes a refresh token exactly once and issues a new pair under the same lock,
// so a concurrent logout cannot be undone by an in-flight refresh. allowed=false revokes the token.
func (s *sessions) rotate(refresh string, allowed bool) (tokenPair, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.refresh[refresh]
	if !ok {
		return tokenPair{}, false, nil
	}
	delete(s.refresh, refresh)
	delete(s.access, v.pair)
	if time.Now().After(v.expires) || !allowed {
		return tokenPair{}, false, nil
	}
	p, err := s.issueLocked(v.userID)
	return p, err == nil, err
}

func (s *sessions) revokeUser(userID int32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.access {
		if v.userID == userID {
			delete(s.access, k)
		}
	}
	for k, v := range s.refresh {
		if v.userID == userID {
			delete(s.refresh, k)
		}
	}
}
