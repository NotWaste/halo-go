package server

import (
	"sync"
	"time"
)

// limiter is a fixed-window attempt counter per client IP with a bounded table.
type limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string]*window
}

type window struct {
	start time.Time
	n     int
}

const maxLimiterKeys = 10000

func newLimiter(max int, per time.Duration) *limiter {
	return &limiter{max: max, window: per, hits: make(map[string]*window)}
}

func (l *limiter) allow(key string) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	w := l.hits[key]
	if w == nil || now.Sub(w.start) >= l.window {
		if len(l.hits) >= maxLimiterKeys {
			for k, v := range l.hits {
				if now.Sub(v.start) >= l.window {
					delete(l.hits, k)
				}
			}
			if len(l.hits) >= maxLimiterKeys {
				return false
			}
		}
		l.hits[key] = &window{start: now, n: 1}
		return true
	}
	w.n++
	return w.n <= l.max
}
