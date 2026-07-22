package main

import (
	"log"
	"math"
	"sync"
)

func cosineSimilarity(a, b []float64) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		dot += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}

type semanticEntry struct {
	model     string
	embedding []float64
	response  *ChatResponse
}

// semanticCache finds a cached response for a prompt that means roughly the
// same thing as an earlier one, even worded differently — unlike cache.go's
// exact hash match. ponytail: linear scan over all entries, fine at demo
// scale; replace with a real vector index (HNSW etc.) well before this holds
// more than a few thousand entries.
type semanticCache struct {
	mu        sync.Mutex
	entries   []semanticEntry
	threshold float64
}

func newSemanticCache(threshold float64) *semanticCache {
	return &semanticCache{threshold: threshold}
}

func (sc *semanticCache) Get(model string, embedding []float64) (*ChatResponse, bool) {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	var best *ChatResponse
	bestScore := 0.0
	seenAny := false
	for _, e := range sc.entries {
		if e.model != model {
			continue
		}
		seenAny = true
		if score := cosineSimilarity(embedding, e.embedding); score > bestScore {
			bestScore = score
			if score >= sc.threshold {
				best = e.response
			} else {
				best = nil
			}
		}
	}
	// Logged unconditionally (not just on hit) — near-miss scores are exactly
	// what threshold tuning needs to see.
	if seenAny {
		log.Printf("semantic cache check: best score %.4f (threshold %.4f, hit=%v)", bestScore, sc.threshold, best != nil)
	}
	return best, best != nil
}

func (sc *semanticCache) Set(model string, embedding []float64, resp *ChatResponse) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	sc.entries = append(sc.entries, semanticEntry{model: model, embedding: embedding, response: resp})
}
