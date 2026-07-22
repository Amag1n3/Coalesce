package main

import "testing"

func TestCacheGetSet(t *testing.T) {
	c := newCache()
	req := ChatRequest{Model: "llama-3.1-8b-instant", Messages: []ChatMessage{{Role: "user", Content: "hi"}}}

	if _, ok := c.Get(req); ok {
		t.Fatal("expected miss on empty cache")
	}

	want := &ChatResponse{ID: "test-1"}
	c.Set(req, want)

	got, ok := c.Get(req)
	if !ok {
		t.Fatal("expected hit after Set")
	}
	if got.ID != want.ID {
		t.Fatalf("got ID %q, want %q", got.ID, want.ID)
	}

	other := ChatRequest{Model: "llama-3.1-8b-instant", Messages: []ChatMessage{{Role: "user", Content: "bye"}}}
	if _, ok := c.Get(other); ok {
		t.Fatal("expected miss for a different request")
	}
}

func BenchmarkCacheGet(b *testing.B) {
	c := newCache()
	req := ChatRequest{Model: "llama-3.1-8b-instant", Messages: []ChatMessage{{Role: "user", Content: "benchmark"}}}
	c.Set(req, &ChatResponse{ID: "bench"})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c.Get(req)
	}
}

func BenchmarkCacheSet(b *testing.B) {
	c := newCache()
	req := ChatRequest{Model: "llama-3.1-8b-instant", Messages: []ChatMessage{{Role: "user", Content: "benchmark"}}}
	resp := &ChatResponse{ID: "bench"}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c.Set(req, resp)
	}
}
