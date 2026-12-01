package spend

import (
	"math"
	"testing"

	"github.com/withworkspace/workspace/internal/config"
	"github.com/withworkspace/workspace/internal/harness"
)

// A model's priced by its own name, whatever a harness calls it.
func TestBareModel(t *testing.T) {
	for in, want := range map[string]string{
		"claude-opus-5-5": "claude-opus-5-5",
		"claude-opus-5-5[context=300k,effort=medium,fast=false]": "claude-opus-5-5",
		"claude-opus-5-5[1m]":        "claude-opus-5-5",
		"claude-opus-5-5-high-fast":  "claude-opus-5-5",
		"anthropic/claude-haiku-5-5": "claude-haiku-5-5",
		"opus":                       "claude-opus-5-5",
		"Haiku":                      "claude-haiku-5-5",
		"gpt-5.5":                    "gpt-5.5",
		"default[]":                  "default",
	} {
		if got := BareModel(in); got != want {
			t.Errorf("BareModel(%q) = %q, want %q", in, got, want)
		}
	}
}

// A price set for a harness's model says over one for the model, which
// says over one for the whole harness, which says over the list price.
func TestPricesFor(t *testing.T) {
	p := Prices{
		"claude-opus-5-5":            {Input: 1},
		"cursor-acp/claude-opus-5-5": {Input: 2},
		"cursor-acp/*":               {Input: 3},
	}
	for _, c := range []struct {
		harness, model string
		want           float64
		from           string
	}{
		{"cursor-acp", "claude-opus-5-5[context=300k]", 2, PricedYours},
		{"claude", "opus", 1, PricedYours},
		{"cursor-acp", "composer-2.5", 3, PricedYours},
		{"claude", "claude-sonnet-5-5", 2, PricedList},
		{"codex", "gpt-5.5", 0, ""},
	} {
		got, from := p.For(c.harness, c.model)
		if got.Input != c.want || from != c.from {
			t.Errorf("%s %s: got %v from %q, want %v from %q", c.harness, c.model, got.Input, from, c.want, c.from)
		}
	}
}

// Tokens are priced as they're read; a model without a price is costed
// by its harness's own figure where it gave one, and isn't otherwise.
// Priced at list, Claude Code's tokens come to what it says they cost.
func TestCost(t *testing.T) {
	var p Prices
	sonnet := Line{Harness: "claude", Usage: harness.Usage{Model: "claude-sonnet-5-5", Input: 1_000_000, Output: 100_000, CacheWrite: 500_000, CacheRead: 10_000_000}}
	if got, from := p.Cost(sonnet); math.Abs(got-(2+1+2+1)) > 1e-9 || from != PricedList {
		t.Errorf("sonnet: %v from %q", got, from)
	}
	pi := Line{Harness: "pi", Usage: harness.Usage{Model: "moonshot/kimi-k3", Output: 5, Cost: 0.07}, Costed: true}
	if got, from := p.Cost(pi); got != 0.07 || from != PricedHarness {
		t.Errorf("pi: %v from %q", got, from)
	}
	if _, from := p.Cost(Line{Harness: "codex", Usage: harness.Usage{Model: "gpt-5.5", Output: 5}}); from != "" {
		t.Errorf("codex priced from %q", from)
	}
	free := Prices{"claude/*": config.Price{}}
	if got, from := free.Cost(sonnet); got != 0 || from != PricedYours {
		t.Errorf("a subscription priced at nothing: %v from %q", got, from)
	}
}
