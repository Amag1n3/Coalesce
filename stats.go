package main

import "sync"

// stats aggregates cost/cache metrics across non-streaming requests.
// ponytail: streaming requests aren't counted here — usage accounting for a
// streamed response needs stream_options/final-usage-chunk handling per
// provider, a separate piece of scope from what tonight covers.
type stats struct {
	mu                 sync.Mutex
	cacheHits          int64
	cacheMisses        int64
	totalTokens        int64
	totalCostUSD       float64
	cachedCostSavedUSD float64
}

func newStats() *stats {
	return &stats{}
}

func (s *stats) recordCacheHit(savedCostUSD float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cacheHits++
	s.cachedCostSavedUSD += savedCostUSD
}

func (s *stats) recordCacheMiss(usage ChatUsage, costUSD float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cacheMisses++
	s.totalTokens += int64(usage.TotalTokens)
	s.totalCostUSD += costUSD
}

type statsSnapshot struct {
	CacheHits           int64   `json:"cache_hits"`
	CacheMisses         int64   `json:"cache_misses"`
	CacheHitRate        float64 `json:"cache_hit_rate"`
	TotalTokens         int64   `json:"total_tokens"`
	TotalCostUSD        float64 `json:"total_cost_usd"`
	CostSavedByCacheUSD float64 `json:"cost_saved_by_cache_usd"`
}

func (s *stats) Snapshot() statsSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()

	var hitRate float64
	if total := s.cacheHits + s.cacheMisses; total > 0 {
		hitRate = float64(s.cacheHits) / float64(total)
	}

	return statsSnapshot{
		CacheHits:           s.cacheHits,
		CacheMisses:         s.cacheMisses,
		CacheHitRate:        hitRate,
		TotalTokens:         s.totalTokens,
		TotalCostUSD:        s.totalCostUSD,
		CostSavedByCacheUSD: s.cachedCostSavedUSD,
	}
}
