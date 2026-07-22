package main

import (
	"math"
	"testing"
)

func TestCosineSimilarityIdentical(t *testing.T) {
	v := []float64{1, 2, 3}
	if got := cosineSimilarity(v, v); math.Abs(got-1) > 1e-9 {
		t.Fatalf("expected ~1.0 for identical vectors, got %v", got)
	}
}

func TestCosineSimilarityOrthogonal(t *testing.T) {
	a := []float64{1, 0}
	b := []float64{0, 1}
	if got := cosineSimilarity(a, b); math.Abs(got) > 1e-9 {
		t.Fatalf("expected ~0.0 for orthogonal vectors, got %v", got)
	}
}

func TestCosineSimilarityOpposite(t *testing.T) {
	a := []float64{1, 2, 3}
	b := []float64{-1, -2, -3}
	if got := cosineSimilarity(a, b); math.Abs(got+1) > 1e-9 {
		t.Fatalf("expected ~-1.0 for opposite vectors, got %v", got)
	}
}

func TestCosineSimilarityMismatchedLength(t *testing.T) {
	if got := cosineSimilarity([]float64{1, 2}, []float64{1, 2, 3}); got != 0 {
		t.Fatalf("expected 0 for mismatched-length vectors, got %v", got)
	}
}

func TestSemanticCacheScopedByModel(t *testing.T) {
	sc := newSemanticCache(0.9)
	sc.Set("model-a", []float64{1, 0}, &ChatResponse{ID: "a"})

	if _, ok := sc.Get("model-b", []float64{1, 0}); ok {
		t.Fatal("expected a miss across different models even with an identical embedding")
	}
	if _, ok := sc.Get("model-a", []float64{1, 0}); !ok {
		t.Fatal("expected a hit for the same model with an identical embedding")
	}
}
