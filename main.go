package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Amag1n3/rate-limiter/limiter"
)

func main() {
	loadEnvFile(".env")

	apiKey := os.Getenv("GROQ_API_KEY")
	if apiKey == "" {
		log.Fatal("GROQ_API_KEY not set (copy .env.example to .env and fill it in)")
	}

	groqEntry := providerEntry{
		provider: &groqClient{apiKey: apiKey},
		breaker:  newCircuitBreaker(3, 15*time.Second),
	}
	// Gemini key is optional at startup: a request only fails if it actually
	// routes to Gemini and no key is configured, surfaced as a normal 502.
	geminiEntry := providerEntry{
		provider: &geminiClient{apiKey: os.Getenv("GEMINI_API_KEY")},
		breaker:  newCircuitBreaker(3, 15*time.Second),
	}
	respCache := newCache()
	st := newStats()
	// Semantic caching (embedding.go, semanticcache.go) is built and unit-tested
	// but deliberately NOT wired in below. Live A/B testing 2026-07-23 found no
	// single threshold reliably separates true paraphrases from the "same
	// template, different entity" false-positive case (e.g. "capital of France"
	// vs "capital of Germany" scored anywhere from 0.75 to 0.82 depending on
	// trivial rewording — directly overlapping genuine paraphrase scores of
	// 0.80-0.91). A demonstrated false positive there means a wrong factual
	// answer served with high confidence — worse than not caching at all.
	// Needs a smarter approach (entity-aware check, LLM-judge confirmation, or
	// a much higher/safer threshold that sacrifices most of the hit rate)
	// before this is safe to enable.
	// ponytail: 10 requests/sec per key, in-memory only — fine for now, revisit if this needs to survive a restart or scale past one instance.
	rateLimiter := limiter.NewTokenBucket(10, time.Second)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /v1/stats", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, st.Snapshot())
	})

	// DEMO_MODE is for a public deployment: no /v1/chat/completions route at
	// all, so there's no way to relay traffic through the keys behind it.
	// The dashboard's numbers still move — a self-generated traffic loop
	// exercises the exact same cache/fallback/stats path, just with a fixed,
	// small prompt set instead of public input.
	if os.Getenv("DEMO_MODE") != "" {
		go runDemoTraffic(groqEntry, respCache, st)
		mux.Handle("/", http.FileServer(http.Dir("demo")))
	} else {
		mux.HandleFunc("POST /v1/chat/completions", chatHandler(groqEntry, geminiEntry, respCache, rateLimiter, st))
	}

	const addr = ":8080"
	log.Printf("Coalesce listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

// providerEntry pairs a provider with its own circuit breaker — the breaker
// tracks the health of the whole provider (its API/network path), not any one
// model, since a provider-wide outage affects every model it serves.
type providerEntry struct {
	provider Provider
	breaker  *circuitBreaker
}

// pickProvider routes by model name. Gemini's models are always "gemini-*";
// everything else goes to Groq. A static two-way switch is all two providers need —
// revisit if a third provider makes this need a real registry.
func pickProvider(model string, groq, gemini providerEntry) providerEntry {
	if strings.HasPrefix(model, "gemini") {
		return gemini
	}
	return groq
}

func chatHandler(groqEntry, geminiEntry providerEntry, respCache *cache, rateLimiter limiter.Limiter, st *stats) http.HandlerFunc {
	resolve := func(model string) providerEntry {
		return pickProvider(model, groqEntry, geminiEntry)
	}

	return func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("Authorization")
		if key == "" {
			key = "anonymous"
		}
		allowed, err := rateLimiter.Allow(r.Context(), key)
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if !allowed {
			w.Header().Set("Retry-After", "1")
			http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
			return
		}

		var req ChatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}

		if req.Stream {
			streamChatCompletion(w, req, resolve)
			return
		}

		resp, err := serveCompletion(req, resolve, respCache, st)
		if err != nil {
			http.Error(w, err.Error(), statusFor(err))
			return
		}
		writeJSON(w, resp)
	}
}

// serveCompletion runs one non-streaming completion through the cache,
// fallback routing, and stats accounting. Shared by chatHandler and, in
// DEMO_MODE, runDemoTraffic — so a public demo's self-generated traffic goes
// through the exact same path real traffic would.
func serveCompletion(req ChatRequest, resolve func(model string) providerEntry, respCache *cache, st *stats) (*ChatResponse, error) {
	if cached, ok := respCache.Get(req); ok {
		st.recordCacheHit(estimateCost(cached.Model, cached.Usage))
		return cached, nil
	}

	resp, err := completeWithFallback(req, resolve)
	if err != nil {
		return nil, err
	}

	respCache.Set(req, resp)
	st.recordCacheMiss(resp.Usage, estimateCost(resp.Model, resp.Usage))
	return resp, nil
}

// completeWithFallback tries req.Model, then each of req.FallbackModels in
// order, skipping any whose provider circuit is currently open. Each candidate
// still goes through withRetry individually before being counted as a failure.
func completeWithFallback(req ChatRequest, resolve func(model string) providerEntry) (*ChatResponse, error) {
	models := append([]string{req.Model}, req.FallbackModels...)

	var lastErr error
	for _, model := range models {
		entry := resolve(model)
		if !entry.breaker.Allow() {
			lastErr = &providerError{statusCode: http.StatusServiceUnavailable, body: model + ": circuit open"}
			continue
		}

		attempt := req
		attempt.Model = model
		attempt.FallbackModels = nil // gateway-internal; never forward to the provider

		var resp *ChatResponse
		err := withRetry(func() error {
			var callErr error
			resp, callErr = entry.provider.ChatCompletion(attempt)
			return callErr
		})
		if err != nil {
			entry.breaker.RecordFailure()
			lastErr = err
			continue
		}

		entry.breaker.RecordSuccess()
		return resp, nil
	}
	return nil, lastErr
}

// streamChatCompletion mirrors completeWithFallback's fallback order, but only
// moves to the next candidate if nothing has been flushed to the client yet —
// same reasoning as withRetry not covering streaming: once bytes are out,
// silently swapping providers would double up a partial response.
func streamChatCompletion(w http.ResponseWriter, req ChatRequest, resolve func(model string) providerEntry) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	headersSent := false
	sendHeaders := func() {
		if headersSent {
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		headersSent = true
	}

	models := append([]string{req.Model}, req.FallbackModels...)
	var lastErr error

	for _, model := range models {
		entry := resolve(model)
		if !entry.breaker.Allow() {
			lastErr = &providerError{statusCode: http.StatusServiceUnavailable, body: model + ": circuit open"}
			continue
		}

		attempt := req
		attempt.Model = model
		attempt.FallbackModels = nil // gateway-internal; never forward to the provider

		flushed := false
		err := entry.provider.StreamChatCompletion(attempt, func(content string) {
			flushed = true
			sendHeaders()
			chunk := ChatStreamChunk{ID: model, Model: model, Choices: []ChatStreamChoice{{Delta: ChatDelta{Content: content}}}}
			data, _ := json.Marshal(chunk)
			fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
		})

		if err == nil {
			entry.breaker.RecordSuccess()
			sendHeaders()
			fmt.Fprint(w, "data: [DONE]\n\n")
			flusher.Flush()
			return
		}

		entry.breaker.RecordFailure()
		lastErr = err
		if flushed {
			fmt.Fprintf(w, "data: {\"error\":%q}\n\n", err.Error())
			flusher.Flush()
			return
		}
		// Nothing flushed yet for this candidate — safe to try the next one.
	}

	http.Error(w, lastErr.Error(), statusFor(lastErr))
}

// statusFor surfaces a providerError's real upstream status (e.g. 503 for an
// open circuit) instead of collapsing every failure into a flat 502.
func statusFor(err error) int {
	var perr *providerError
	if errors.As(err, &perr) {
		return perr.statusCode
	}
	return http.StatusBadGateway
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// loadEnvFile is a minimal .env reader — no viper/godotenv dependency for one lookup table.
func loadEnvFile(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		os.Setenv(strings.TrimSpace(key), strings.TrimSpace(value))
	}
}
