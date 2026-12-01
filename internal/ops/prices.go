package ops

import (
	"fmt"
	"maps"
	"slices"

	"github.com/withworkspace/workspace/internal/config"
	"github.com/withworkspace/workspace/internal/spend"
)

// priceSettings are Settings' prices ([prices.<name>]): a row for each
// model agents have spent on (as it's priced, whatever a harness calls
// it), one for everything on each harness they've spent through, and one
// for each name a price is already set for. Where ws.toml or
// ws.local.toml can't be read (missing, or TOML that doesn't parse), it's
// the rows for what's been spent on alone.
func priceSettings(root string) []settingDef {
	var set []map[string]config.Price
	if team, local, err := config.Layers(root); err == nil {
		set = []map[string]config.Price{team.Prices, local.Prices}
	}
	seen, _ := spend.Models(root)
	names := map[string]string{} // name: what its row's called
	for _, m := range seen {
		if m.Model != "" {
			names[spend.BareModel(m.Model)] = spend.BareModel(m.Model)
		}
		names[m.Harness+"/*"] = "Everything on " + m.Harness
	}
	for _, layer := range set {
		for name := range layer {
			if _, ok := names[name]; !ok {
				names[name] = name
			}
		}
	}
	var defs []settingDef
	// Models first, then each harness's everything.
	order := slices.SortedFunc(maps.Keys(names), func(a, b string) int {
		wa, wb := len(a) > 2 && a[len(a)-2:] == "/*", len(b) > 2 && b[len(b)-2:] == "/*"
		switch {
		case wa != wb && wa:
			return 1
		case wa != wb:
			return -1
		case a < b:
			return -1
		case a > b:
			return 1
		}
		return 0
	})
	for _, name := range order {
		defs = append(defs, priceSetting(name, names[name]))
	}
	return defs
}

// priceSetting is one name's price: its default ws's list price, or none.
func priceSetting(name, label string) settingDef {
	get := func(prices map[string]config.Price) any {
		if p, ok := prices[name]; ok {
			return p
		}
		return nil
	}
	about := ""
	if len(name) > 2 && name[len(name)-2:] == "/*" {
		about = "Every model on it, over the rows above."
	} else if _, from := (spend.Prices{}).For("", name); from == "" {
		about = "No list price: what it's spent isn't counted in dollars until it has one."
	}
	return settingDef{
		section: "prices", key: name, label: label, about: about, kind: "price",
		team:  func(c *config.Config) any { return get(c.Prices) },
		yours: func(l *config.LocalConfig) any { return get(l.Prices) },
		def: func(config.Config) any {
			if p, from := (spend.Prices{}).For("", name); from != "" {
				return p
			}
			return nil
		},
		set: func(l *config.LocalConfig, v any) error {
			if v == nil {
				delete(l.Prices, name)
				return nil
			}
			p, err := priceOf(v)
			if err != nil {
				return err
			}
			if l.Prices == nil {
				l.Prices = map[string]config.Price{}
			}
			l.Prices[name] = p
			return nil
		},
	}
}

// priceOf is a price as the page sends it: {input, output, cacheWrite,
// cacheRead}, none below nothing.
func priceOf(v any) (config.Price, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return config.Price{}, fmt.Errorf("a price is input, output, cacheWrite and cacheRead")
	}
	var p config.Price
	for key, to := range map[string]*float64{"input": &p.Input, "output": &p.Output, "cacheWrite": &p.CacheWrite, "cacheRead": &p.CacheRead} {
		raw, ok := m[key]
		if !ok {
			continue
		}
		f, ok := raw.(float64)
		if !ok || f < 0 {
			return config.Price{}, fmt.Errorf("%s is a price, nothing or more", key)
		}
		*to = f
	}
	return p, nil
}
