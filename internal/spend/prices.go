package spend

import (
	"regexp"
	"strings"

	"github.com/withworkspace/workspace/internal/config"
)

// What's spent is kept as tokens; what they cost is worked out as it's
// read, from a price for each model: yours or the team's ([prices]) where
// one's set, else ws's list price for it, else the harness's own figure
// where it gave one (pi's, through OpenRouter). A model with none of
// these isn't priced: its tokens are shown, its cost isn't.

// List prices, in US dollars a million tokens: Anthropic's own, as of
// 2026-11. Cache writes are at the hour-long cache's (twice the input
// price), which is what Claude Code writes at: priced so, a crew's
// session comes to what Claude Code says it does.
var listPrices = map[string]config.Price{
	"claude-fable-5-2":  {Input: 8, Output: 40, CacheWrite: 16, CacheRead: 0.20},
	"claude-fable-5-1":  {Input: 10, Output: 50, CacheWrite: 20, CacheRead: 0.25},
	"claude-fable-5":    {Input: 10, Output: 50, CacheWrite: 20, CacheRead: 1},
	"claude-opus-5-5":   {Input: 4, Output: 20, CacheWrite: 8, CacheRead: 0.20},
	"claude-opus-5":     {Input: 5, Output: 25, CacheWrite: 10, CacheRead: 0.50},
	"claude-opus-4-8":   {Input: 5, Output: 25, CacheWrite: 10, CacheRead: 0.50},
	"claude-sonnet-5-5": {Input: 2, Output: 10, CacheWrite: 4, CacheRead: 0.10},
	"claude-sonnet-5":   {Input: 2, Output: 10, CacheWrite: 4, CacheRead: 0.20},
	"claude-haiku-5-5":  {Input: 0.10, Output: 0.50, CacheWrite: 0.20, CacheRead: 0.01},
}

// aliases are the short names harnesses run models by.
var aliases = map[string]string{
	"fable":  "claude-fable-5-2",
	"opus":   "claude-opus-5-5",
	"sonnet": "claude-sonnet-5-5",
	"haiku":  "claude-haiku-5-5",
}

// modelSuffix is what a harness adds to a model's name for how it runs it
// (Cursor's CLI: "claude-opus-5-5-high-fast"), which doesn't change its
// price here.
var modelSuffix = regexp.MustCompile(`-(?:none|minimal|low|medium|high|xhigh|max|extra-high|thinking|fast)$`)

// BareModel is a model as it's priced: without what a harness adds to its
// name (Cursor's ACP's "[context=300k,…]", Claude Code's "[1m]", an
// effort), or the provider it's reached through ("anthropic/…"), and by
// its full name where it's run by a short one.
func BareModel(model string) string {
	m := strings.ToLower(strings.TrimSpace(model))
	if i := strings.IndexByte(m, '['); i >= 0 {
		m = m[:i]
	}
	if i := strings.LastIndexByte(m, '/'); i >= 0 {
		m = m[i+1:]
	}
	for {
		bare := modelSuffix.ReplaceAllString(m, "")
		if bare == m {
			break
		}
		m = bare
	}
	if full, ok := aliases[m]; ok {
		return full
	}
	return m
}

// Where a price came from.
const (
	PricedYours   = "set" // [prices]: yours or the team's
	PricedList    = "list"
	PricedHarness = "harness" // the harness's own figure
)

// Prices are the prices set ([prices]), to work out what's spent with.
type Prices map[string]config.Price

// For is the price of tokens spent on model through harnessName, and
// where it came from: "" for none.
func (p Prices) For(harnessName, model string) (config.Price, string) {
	bare := BareModel(model)
	for _, key := range []string{harnessName + "/" + model, harnessName + "/" + bare, model, bare, harnessName + "/*"} {
		if price, ok := p[key]; ok {
			return price, PricedYours
		}
	}
	if price, ok := listPrices[bare]; ok {
		return price, PricedList
	}
	return config.Price{}, ""
}

// Cost is what l cost, and where its price came from: "" where it has no
// price (and isn't costed by its harness), when its cost isn't known.
func (p Prices) Cost(l Line) (float64, string) {
	if price, from := p.For(l.Harness, l.Model); from != "" {
		return (float64(l.Input)*price.Input + float64(l.Output)*price.Output +
			float64(l.CacheWrite)*price.CacheWrite + float64(l.CacheRead)*price.CacheRead) / 1e6, from
	}
	if l.Costed {
		return l.Cost, PricedHarness
	}
	return 0, ""
}
