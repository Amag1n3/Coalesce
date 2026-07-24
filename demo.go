package main

import (
	"log"
	"time"
)

// runDemoTraffic keeps a public read-only demo's stats moving without ever
// exposing a provider-facing endpoint. It replays a small fixed prompt set
// through serveCompletion — the same path real traffic takes — so the
// dashboard shows real cache hits, tokens, and cost, just self-generated.
// ponytail: fixed 20s cadence and 4-prompt set, both hardcoded — revisit if the demo ever needs to look busier than one request every 20s.
func runDemoTraffic(groqEntry providerEntry, respCache *cache, st *stats) {
	prompts := []string{
		"What is the capital of France?",
		"Write a haiku about Go channels.",
		"What is the capital of France?", // repeat on purpose: a real cache hit
		"Explain what a circuit breaker does in one sentence.",
	}
	resolve := func(model string) providerEntry { return groqEntry }

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for i := 0; ; i++ {
		req := ChatRequest{
			Model:    "llama-3.1-8b-instant",
			Messages: []ChatMessage{{Role: "user", Content: prompts[i%len(prompts)]}},
		}
		if _, err := serveCompletion(req, resolve, respCache, st); err != nil {
			log.Printf("demo traffic: %v", err)
		}
		<-ticker.C
	}
}
