package pricing

import (
	"math"
	"testing"
)

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"claude-fable-5[1m]":        "claude-fable-5",
		"claude-haiku-4-5-20251001": "claude-haiku-4-5",
		"anthropic.claude-opus-5-5": "claude-opus-5-5",
		"Claude-Opus-5-5":           "claude-opus-5-5",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCost(t *testing.T) {
	// opus-5-5: 1M each of input/output/write/read = 4 + 20 + 8 + 0.20
	got, ok := Cost("claude-opus-5-5", 1e6, 1e6, 1e6, 1e6)
	if !ok || math.Abs(got-32.20) > 1e-9 {
		t.Fatalf("Cost = %v, %v; want 32.20, true", got, ok)
	}
	if _, ok := Cost("gpt-6.3-astra", 1, 1, 1, 1); ok {
		t.Error("non-Claude model should be unpriced")
	}
}
