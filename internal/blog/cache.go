package blog

import (
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// ttlCache memoizes small, expensive public outputs (feeds, sitemaps) for a short time.
type ttlCache struct {
	sf  singleflight.Group // one loader per key; concurrent misses wait for it
	mu  sync.Mutex
	ttl time.Duration
	m   map[string]cacheEntry
	gen uint64 // bumped by clear; loads started before a clear are not stored
}

type cacheEntry struct {
	at  time.Time
	val any
}

const maxCacheEntries = 256

func (c *ttlCache) get(key string, load func() (any, error)) (any, error) {
	c.mu.Lock()
	if e, ok := c.m[key]; ok && time.Since(e.at) < c.ttl {
		c.mu.Unlock()
		return e.val, nil
	}
	gen := c.gen
	c.mu.Unlock()
	v, err, _ := c.sf.Do(key, load)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.gen {
		return v, nil // content changed while loading; do not cache stale data
	}
	if c.m == nil || len(c.m) >= maxCacheEntries {
		c.m = make(map[string]cacheEntry)
	}
	c.m[key] = cacheEntry{at: time.Now(), val: v}
	return v, nil
}

func (c *ttlCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m = nil
	c.gen++
}
