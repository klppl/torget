package web

import (
	"sync"
	"time"
)

const (
	// cacheMax bounds the number of cached pages. The key space is views ×
	// hidden-source combinations, so it is small in practice; when it is
	// full everything is dropped rather than tracking recency.
	cacheMax = 64
	// cacheTTL keeps relative ages ("3h") from going stale for long if the
	// scheduler stops calling Invalidate.
	cacheTTL = 5 * time.Minute
)

type cacheEntry struct {
	body    []byte
	ctype   string
	etag    string
	created time.Time
}

// pageCache holds rendered pages. It is safe for concurrent use.
type pageCache struct {
	mu      sync.Mutex
	gen     uint64 // bumped by invalidate
	entries map[string]*cacheEntry
}

func newPageCache() *pageCache {
	return &pageCache{entries: make(map[string]*cacheEntry)}
}

func (c *pageCache) generation() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gen
}

func (c *pageCache) get(key string, now time.Time) (*cacheEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok || now.Sub(e.created) > cacheTTL || now.Before(e.created) {
		return nil, false
	}
	return e, true
}

// put stores e under key unless the cache was invalidated since gen was read,
// so a render that raced with new data is not kept.
func (c *pageCache) put(key string, e *cacheEntry, gen uint64, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.gen {
		return
	}
	if len(c.entries) >= cacheMax {
		clear(c.entries)
	}
	e.created = now
	c.entries[key] = e
}

func (c *pageCache) invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	clear(c.entries)
}
