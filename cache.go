package main

import (
	"crypto/sha256"
	"encoding/json"
	"sync"
)

// cache is a process-local exact-match response cache.
// ponytail: unbounded map, no eviction/TTL — add LRU/TTL if memory becomes a concern.
type cache struct {
	mu    sync.Mutex
	items map[string]*ChatResponse
}

func newCache() *cache {
	return &cache{items: make(map[string]*ChatResponse)}
}

func cacheKey(req ChatRequest) string {
	b, _ := json.Marshal(req)
	sum := sha256.Sum256(b)
	return string(sum[:])
}

func (c *cache) Get(req ChatRequest) (*ChatResponse, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	resp, ok := c.items[cacheKey(req)]
	return resp, ok
}

func (c *cache) Set(req ChatRequest, resp *ChatResponse) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items[cacheKey(req)] = resp
}
