package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

const oneModelPricing = `{"version":1,"currency":"USD","models":[{"id":"test-model","tiers":[{"input_per_mtok":1,"cached_input_per_mtok":0.1,"output_per_mtok":2}]}]}`

func TestLoadPricingPrecedence(t *testing.T) {
	root := t.TempDir()
	explicit := filepath.Join(root, "explicit.json")
	fromEnv := filepath.Join(root, "env.json")
	configHome := filepath.Join(root, "xdg")
	configFile := filepath.Join(configHome, "sakana-usage", "pricing.json")
	writeFile(t, explicit, oneModelPricing)
	writeFile(t, fromEnv, oneModelPricing)
	writeFile(t, configFile, oneModelPricing)

	t.Setenv("SAKANA_USAGE_PRICING", "")
	t.Setenv("XDG_CONFIG_HOME", configHome)
	if p, err := loadPricing(explicit); err != nil || p.Origin != explicit {
		t.Fatalf("explicit: origin=%v err=%v", p, err)
	}
	t.Setenv("SAKANA_USAGE_PRICING", fromEnv)
	if p, err := loadPricing(""); err != nil || p.Origin != fromEnv {
		t.Fatalf("env: origin=%v err=%v", p, err)
	}
	if p, err := loadPricing(explicit); err != nil || p.Origin != explicit {
		t.Fatalf("explicit over env: origin=%v err=%v", p, err)
	}
	t.Setenv("SAKANA_USAGE_PRICING", "")
	if p, err := loadPricing(""); err != nil || p.Origin != configFile {
		t.Fatalf("config: origin=%v err=%v", p, err)
	}
	if _, err := loadPricing(filepath.Join(root, "missing.json")); err == nil {
		t.Fatal("missing explicit file should fail")
	}
}

func TestParsePricingValidation(t *testing.T) {
	cases := map[string]string{
		"invalid json":       `{`,
		"empty models":       `{"models":[]}`,
		"empty id":           `{"models":[{"id":"","tiers":[{"input_per_mtok":1,"cached_input_per_mtok":1,"output_per_mtok":1}]}]}`,
		"no tiers":           `{"models":[{"id":"x","tiers":[]}]}`,
		"bad effective date": `{"models":[{"id":"x","effective_from":"nope","tiers":[{"input_per_mtok":1,"cached_input_per_mtok":1,"output_per_mtok":1}]}]}`,
		"negative rate":      `{"models":[{"id":"x","tiers":[{"input_per_mtok":-1,"cached_input_per_mtok":1,"output_per_mtok":1}]}]}`,
	}
	for name, body := range cases {
		if _, err := parsePricing([]byte(body), "test"); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if _, err := parsePricing([]byte(`{"models":[{"id":"x","effective_from":"2026-12-15","tiers":[{"input_per_mtok":1,"cached_input_per_mtok":1,"output_per_mtok":1}]}]}`), "test"); err != nil {
		t.Fatalf("date-only effective_from should parse: %v", err)
	}
}

func TestChooseTierFallback(t *testing.T) {
	max := uint64(100)
	tiers := []PriceTier{
		{MaxInputTokens: &max, InputPerMTok: 1},
		{InputPerMTok: 2},
	}
	if got := chooseTier(tiers, 50, 0); got.InputPerMTok != 1 {
		t.Fatalf("small context tier=%+v", got)
	}
	if got := chooseTier(tiers, 0, 50); got.InputPerMTok != 1 {
		t.Fatalf("fallback to input tokens tier=%+v", got)
	}
	if got := chooseTier(tiers, 101, 0); got.InputPerMTok != 2 {
		t.Fatalf("large context tier=%+v", got)
	}
}
