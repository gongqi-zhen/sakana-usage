package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

//go:embed pricing.default.json
var defaultPricingJSON []byte

// PriceTier is one pricing bracket. MaxInputTokens == nil means there is no
// upper bound on the input context.
type PriceTier struct {
	MaxInputTokens     *uint64 `json:"max_input_tokens,omitempty"`
	InputPerMTok       float64 `json:"input_per_mtok"`
	CachedInputPerMTok float64 `json:"cached_input_per_mtok"`
	OutputPerMTok      float64 `json:"output_per_mtok"`
}

// PricingModel is one versioned model entry. Aliases let a session that only
// recorded an alias (for example "fugu-max") resolve to the price that was
// effective at the time of the request.
type PricingModel struct {
	ID            string      `json:"id"`
	Aliases       []string    `json:"aliases,omitempty"`
	EffectiveFrom string      `json:"effective_from,omitempty"`
	Tiers         []PriceTier `json:"tiers"`

	effective time.Time
}

// PricingConfig is the editable pricing data file.
type PricingConfig struct {
	Version  int            `json:"version"`
	Currency string         `json:"currency"`
	Source   string         `json:"source,omitempty"`
	Note     string         `json:"note,omitempty"`
	Models   []PricingModel `json:"models"`
}

// PricingTable is a loaded pricing configuration.
type PricingTable struct {
	Config PricingConfig
	Origin string // "embedded default" or the path that was loaded
}

// loadPricing reads pricing in this order:
//  1. --pricing PATH
//  2. SAKANA_USAGE_PRICING
//  3. ~/.config/sakana-usage/pricing.json (or $XDG_CONFIG_HOME/...)
//  4. the embedded default
func loadPricing(explicitPath string) (*PricingTable, error) {
	var data []byte
	var origin string

	switch {
	case explicitPath != "":
		b, err := os.ReadFile(explicitPath)
		if err != nil {
			return nil, fmt.Errorf("read pricing file %s: %w", explicitPath, err)
		}
		data, origin = b, explicitPath

	case os.Getenv("SAKANA_USAGE_PRICING") != "":
		p := os.Getenv("SAKANA_USAGE_PRICING")
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("read pricing file %s (SAKANA_USAGE_PRICING): %w", p, err)
		}
		data, origin = b, p

	default:
		if p := userPricingPath(); p != "" {
			b, err := os.ReadFile(p)
			switch {
			case err == nil:
				data, origin = b, p
			case !os.IsNotExist(err):
				return nil, fmt.Errorf("read pricing file %s: %w", p, err)
			}
		}
		if data == nil {
			data, origin = defaultPricingJSON, "embedded default"
		}
	}

	return parsePricing(data, origin)
}

func userPricingPath() string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "sakana-usage", "pricing.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "sakana-usage", "pricing.json")
}

func parsePricing(data []byte, origin string) (*PricingTable, error) {
	var cfg PricingConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse pricing (%s): %w", origin, err)
	}
	if len(cfg.Models) == 0 {
		return nil, fmt.Errorf("pricing (%s): no models configured", origin)
	}
	for i := range cfg.Models {
		m := &cfg.Models[i]
		if m.ID == "" {
			return nil, fmt.Errorf("pricing (%s): model[%d] has an empty id", origin, i)
		}
		if len(m.Tiers) == 0 {
			return nil, fmt.Errorf("pricing (%s): model %q has no tiers", origin, m.ID)
		}
		if m.EffectiveFrom != "" {
			t, err := parsePricingTime(m.EffectiveFrom)
			if err != nil {
				return nil, fmt.Errorf("pricing (%s): model %q effective_from %q: %w", origin, m.ID, m.EffectiveFrom, err)
			}
			m.effective = t
		}
		for j, tier := range m.Tiers {
			if tier.InputPerMTok < 0 || tier.CachedInputPerMTok < 0 || tier.OutputPerMTok < 0 {
				return nil, fmt.Errorf("pricing (%s): model %q tier %d has a negative rate", origin, m.ID, j)
			}
		}
	}
	return &PricingTable{Config: cfg, Origin: origin}, nil
}

func parsePricingTime(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	return time.Parse("2006-01-02", s)
}

// Cost estimates the cost of one usage event. contextTokens is the prompt size
// of the request (used for tier selection); when it is zero, inputTokens is
// used instead. It returns false when no pricing entry applies.
func (t *PricingTable) Cost(model string, at time.Time, input, cached, output, contextTokens uint64) (float64, bool) {
	if t == nil || model == "" {
		return 0, false
	}

	best := -1
	var bestEffective time.Time
	bestExact := false
	for i := range t.Config.Models {
		m := &t.Config.Models[i]
		exact := m.ID == model
		match := exact
		if !match {
			for _, alias := range m.Aliases {
				if alias == model {
					match = true
					break
				}
			}
		}
		if !match {
			continue
		}
		if !m.effective.IsZero() && at.Before(m.effective) {
			continue
		}
		if best == -1 ||
			m.effective.After(bestEffective) ||
			(m.effective.Equal(bestEffective) && exact && !bestExact) {
			best = i
			bestEffective = m.effective
			bestExact = exact
		}
	}
	if best == -1 {
		return 0, false
	}

	m := &t.Config.Models[best]
	tier := chooseTier(m.Tiers, contextTokens, input)
	if cached > input {
		cached = input
	}
	uncached := input - cached
	cost := (float64(uncached)*tier.InputPerMTok +
		float64(cached)*tier.CachedInputPerMTok +
		float64(output)*tier.OutputPerMTok) / 1_000_000
	return cost, true
}

func chooseTier(tiers []PriceTier, contextTokens, inputTokens uint64) PriceTier {
	n := contextTokens
	if n == 0 {
		n = inputTokens
	}
	for _, tier := range tiers {
		if tier.MaxInputTokens == nil || n <= *tier.MaxInputTokens {
			return tier
		}
	}
	return tiers[len(tiers)-1]
}
