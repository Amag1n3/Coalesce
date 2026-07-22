package main

import (
	"encoding/json"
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

	groq := &groqClient{apiKey: apiKey}
	// Gemini key is optional at startup: a request only fails if it actually
	// routes to Gemini and no key is configured, surfaced as a normal 502.
	gemini := &geminiClient{apiKey: os.Getenv("GEMINI_API_KEY")}
	respCache := newCache()
	// ponytail: 10 requests/sec per key, in-memory only — fine for Phase 0/1, revisit if this needs to survive a restart or scale past one instance.
	rateLimiter := limiter.NewTokenBucket(10, time.Second)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})
	mux.HandleFunc("POST /v1/chat/completions", chatHandler(groq, gemini, respCache, rateLimiter))

	const addr = ":8080"
	log.Printf("Coalesce listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

// pickProvider routes by model name. Gemini's models are always "gemini-*";
// everything else goes to Groq. A static two-way switch is all two providers need —
// revisit if a third provider makes this need a real registry.
func pickProvider(model string, groq, gemini Provider) Provider {
	if strings.HasPrefix(model, "gemini") {
		return gemini
	}
	return groq
}

func chatHandler(groq, gemini Provider, respCache *cache, rateLimiter limiter.Limiter) http.HandlerFunc {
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

		provider := pickProvider(req.Model, groq, gemini)

		if req.Stream {
			streamChatCompletion(w, provider, req)
			return
		}

		if cached, ok := respCache.Get(req); ok {
			writeJSON(w, cached)
			return
		}

		var resp *ChatResponse
		err = withRetry(func() error {
			var callErr error
			resp, callErr = provider.ChatCompletion(req)
			return callErr
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}

		respCache.Set(req, resp)
		writeJSON(w, resp)
	}
}

// streamChatCompletion is deliberately not wrapped in withRetry: once a chunk has
// been flushed to the client, transparently retrying would double up a
// partially-delivered response. Real fix: track "have we flushed yet" and only
// retry the pre-first-byte window — not needed until this is an actual problem.
func streamChatCompletion(w http.ResponseWriter, provider Provider, req ChatRequest) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	err := provider.StreamChatCompletion(req, func(content string) {
		chunk := ChatStreamChunk{ID: req.Model, Choices: []ChatStreamChoice{{Delta: ChatDelta{Content: content}}}}
		data, _ := json.Marshal(chunk)
		fmt.Fprintf(w, "data: %s\n\n", data)
		flusher.Flush()
	})
	if err != nil {
		fmt.Fprintf(w, "data: {\"error\":%q}\n\n", err.Error())
		flusher.Flush()
		return
	}

	fmt.Fprint(w, "data: [DONE]\n\n")
	flusher.Flush()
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
