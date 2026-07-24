# Coalesce

A production-grade LLM gateway in Go — routes chat completions across multiple providers behind one OpenAI-compatible API, with per-key rate limiting, response caching, circuit breakers, caller-opt-in fallback, and real cost/token accounting.

[![Go Version](https://img.shields.io/badge/go-1.26+-00ADD8?style=flat&logo=go)](https://go.dev/)
[![Benchmarks](https://github.com/Amag1n3/Coalesce/actions/workflows/benchmarks.yml/badge.svg)](https://github.com/Amag1n3/Coalesce/actions/workflows/benchmarks.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/Amag1n3/Coalesce)](https://goreportcard.com/report/github.com/Amag1n3/Coalesce)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**[Live demo →](https://coalesce-demo.onrender.com)** — a real deployment, self-exercising, dashboard shows real cache/cost numbers. Read-only: no public chat endpoint. *(placeholder URL until deployed — see [Hosting the demo](#hosting-the-demo))*

---

## Contents

- [Features](#features)
- [Quick Start](#quick-start)
- [Architecture](#architecture)
- [API Reference](#api-reference)
- [Project Layout](#project-layout)
- [Tests & Benchmarks](#tests--benchmarks)
- [Hosting the demo](#hosting-the-demo)
- [Design Decisions](#design-decisions)

---

## Features

- **Multi-provider routing** — Groq and Gemini behind one unified, OpenAI-compatible request/response shape
- **Per-key rate limiting** — token bucket, reused as a real Go module dependency from [`rate-limiter`](https://github.com/Amag1n3/rate-limiter), a separate project of mine
- **Response caching** — exact-match, ~600x speedup on a repeated query (380ms → 0.6ms against the live Groq API)
- **Circuit breaker per provider** — closed/open/half-open state machine, exactly one recovery probe in flight at a time, zero-allocation health check
- **Caller-opt-in fallback** — a request can list fallback models to try if the primary provider's circuit is open; Coalesce never silently substitutes a model the caller didn't ask for
- **Streaming** — SSE passthrough for both providers, normalized into one delta format
- **Retry with backoff** — exponential backoff + jitter, but only for transient failures (5xx/429) — a 400 fails fast, it won't succeed on retry
- **Cost/token accounting** — real per-request usage and USD cost, exposed via `/v1/stats`

---

## Quick Start

```bash
git clone https://github.com/Amag1n3/Coalesce.git
cd Coalesce
cp .env.example .env   # fill in GROQ_API_KEY (required) and GEMINI_API_KEY (optional)
go run .
```

```bash
curl localhost:8080/v1/chat/completions \
  -H "Authorization: my-api-key" \
  -d '{"model":"llama-3.1-8b-instant","messages":[{"role":"user","content":"hi"}]}'
```

Both [Groq](https://console.groq.com) and [Google AI Studio](https://aistudio.google.com) have genuinely free, no-card API tiers — no billing setup needed to run this.

---

## Architecture

```mermaid
flowchart LR
    A[Client] -->|HTTP/SSE| B[Auth / Key]
    B --> C[Rate Limiter<br/>token bucket, per-key]
    C --> D{Cache Lookup<br/>exact hash match}
    D -->|HIT| H[Return cached response]
    D -->|MISS| E[Router<br/>picks provider by model<br/>+ caller's fallback_models]
    E --> F[Circuit Breaker<br/>closed / open / half-open, per provider]
    F --> G[Provider Adapter<br/>unified request → provider shape]
    G --> U[(Upstream API<br/>Groq / Gemini)]
    U --> R[Response Translator<br/>→ unified shape, streams live]
    R --> W[Cache Write + Cost/Token Accounting]
    W --> Z[Client<br/>streamed or full response]
    H --> Z
```

---

## API Reference

| Endpoint | Description |
|---|---|
| `POST /v1/chat/completions` | Chat completions — OpenAI-compatible request/response shape |
| `GET /v1/stats` | Cache hit rate, total tokens, total cost, cost saved by caching |
| `GET /healthz` | Liveness check |

**Basic request:**
```json
{
  "model": "llama-3.1-8b-instant",
  "messages": [{"role": "user", "content": "hi"}]
}
```

**Streaming** — add `"stream": true`, response comes back as SSE `data: {...}` chunks ending in `data: [DONE]`.

**Fallback** — add `"fallback_models": ["llama-3.1-8b-instant"]`. If the primary model's provider circuit is open (or the request ultimately fails), Coalesce tries each fallback in order. The response's `model` field always reflects which model actually answered.

**Response usage/cost example:**
```json
{
  "id": "chatcmpl-...",
  "model": "llama-3.1-8b-instant",
  "choices": [{"message": {"role": "assistant", "content": "..."}}],
  "usage": {"prompt_tokens": 41, "completion_tokens": 8, "total_tokens": 49}
}
```

---

## Project Layout

```
.
├── main.go                  # Server, routing, request handling, fallback orchestration
├── demo.go                  # DEMO_MODE self-traffic loop for the public read-only demo
├── demo/index.html          # Static dashboard, polls /v1/stats — served only in DEMO_MODE
├── render.yaml              # Blueprint for the demo deployment
├── schema.go                # Unified request/response types, Provider interface
├── groq.go                  # Groq adapter (chat + streaming)
├── gemini.go                # Gemini adapter (chat + streaming)
├── cache.go                 # Exact-match response cache
├── retry.go                 # Retryable-vs-not error classification, backoff
├── circuitbreaker.go        # Per-provider closed/open/half-open state machine
├── stats.go                 # Cost/token accounting aggregation
├── pricing.go                # Per-model USD pricing table
├── embedding.go              # Gemini embedding adapter (semantic cache — not enabled, see below)
├── semanticcache.go          # Cosine-similarity cache (semantic cache — not enabled, see below)
└── *_test.go                 # Unit tests + benchmarks alongside each package
```

---

## Tests & Benchmarks

```bash
go test ./...
go test -bench=. -benchmem ./...
```

Refreshed automatically on every push to `main` by [`.github/workflows/benchmarks.yml`](.github/workflows/benchmarks.yml) — the block below is CI output, not a hand-pasted snapshot.

<!-- BENCH:START -->
```
BenchmarkCacheGet-4                      	 2334604	       510.7 ns/op	     208 B/op	       3 allocs/op
BenchmarkCacheSet-4                      	 2293597	       522.1 ns/op	     208 B/op	       3 allocs/op
BenchmarkCircuitBreakerAllow-4           	191132616	         6.273 ns/op	       0 B/op	       0 allocs/op
BenchmarkCircuitBreakerAllowParallel-4   	52497560	        22.38 ns/op	       0 B/op	       0 allocs/op
```
<!-- BENCH:END -->

The circuit breaker's health check is zero-allocation and stays fast even under real concurrent contention (`AllowParallel` — multiple goroutines hitting the same lock).

---

## Hosting the demo

The live demo is this same binary, deployed with `DEMO_MODE=1`. That flag removes the `/v1/chat/completions` route entirely — there is no code path from a public request to a provider call. A background loop (`demo.go`) replays a fixed 4-prompt set through the exact same cache/fallback/stats logic every 20s, so `/v1/stats` and the dashboard show real, moving numbers without ever taking public input.

To deploy your own instance on [Render](https://render.com)'s free tier:

1. Push this repo to GitHub (already done if you're reading this there).
2. On Render: **New → Blueprint**, connect the `Amag1n3/Coalesce` repo. Render reads [`render.yaml`](render.yaml) and proposes the service.
3. It will prompt for `GROQ_API_KEY` (marked as a secret in the blueprint, never committed) — paste a real key from [Groq's free tier](https://console.groq.com).
4. Deploy. First build takes a minute or two.
5. Free-tier services sleep after 15 minutes with no inbound HTTP traffic and cold-start (~30-50s) on the next visit — expected for a demo, not a bug.
6. Copy the URL Render gives you and swap it into the **Live demo** link at the top of this README.

---

## Design Decisions

**Why reuse the rate limiter instead of writing a new one?** It's a separate, already-shipped project of mine ([`rate-limiter`](https://github.com/Amag1n3/rate-limiter)), imported here as a real Go module dependency. Coalesce calls its `limiter.Limiter` interface directly rather than the package's own HTTP middleware, since that middleware keys on client IP — Coalesce needs per-API-key limiting instead.

**Why per-provider circuit breakers, not per-model?** A provider outage (Groq's API being down, say) affects every model that provider serves. Scoping the breaker to the model instead would mean a failing model doesn't protect sibling models on the same, likely-struggling backend.

**Why caller-opt-in fallback instead of automatic failover?** Groq and Gemini don't share a model catalog — there's no "equivalent" model to silently fail over to. Coalesce never substitutes a model the caller didn't explicitly list; the caller specifies `fallback_models` and gets exactly the failover behavior they asked for, matching how gateways like LiteLLM handle this in practice.

**Why isn't streaming retried?** Once a chunk has been flushed to the client, retrying (or failing over) would double up a partial response. Both retry and fallback logic check whether anything's been flushed yet before considering a second attempt.

**Why is semantic caching built but not enabled?** A cosine-similarity cache (Gemini embeddings, `SEMANTIC_SIMILARITY` task type) was built and tuned against real data — but live A/B testing found that the classic hard case for this technique (same sentence template, different entity — "what is the capital of France?" vs "...of Germany?") scores anywhere from 0.75 to 0.82+ depending on incidental rewording, fully overlapping genuine-paraphrase scores (0.80-0.91). No single threshold reliably tells the two apart, and a false positive here means serving a factually wrong answer with high confidence. Rather than ship that, the code stays in the repo (fully unit-tested) but disabled, pending a smarter matching strategy — an entity-aware check or an LLM-judge confirmation step, not just a different threshold.

**Why does the public demo run its own traffic instead of accepting real requests?** A public `/v1/chat/completions` is an open invitation to burn a free-tier API quota (or worse, get hammered). Removing the route entirely — rather than rate-limiting it harder — means there's no code path to audit for abuse in the first place.
