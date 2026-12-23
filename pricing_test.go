package main

import (
	"math"
	"testing"
	"time"
)

func testPricing(t *testing.T) *PricingTable {
	t.Helper()
	p, err := parsePricing(defaultPricingJSON, "test")
	if err != nil {
		t.Fatalf("parse default pricing: %v", err)
	}
	return p
}

func almostEqual(a, b float64) bool {
	return math.Abs(a-b) < 1e-9
}

func TestPricingAliasAndEffectiveDate(t *testing.T) {
	p := testPricing(t)

	// fugu-max pointed to v1.0 before 2026-12-15 and v2.0 from that date.
	before, ok := p.Cost("fugu-max", time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC), 1_000_000, 0, 0, 100_000)
	if !ok || !almostEqual(before, 2.0) {
		t.Fatalf("before v2: cost=%v ok=%v, want 2.0 true", before, ok)
	}
	after, ok := p.Cost("fugu-max", time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC), 1_000_000, 0, 0, 100_000)
	if !ok || !almostEqual(after, 1.0) {
		t.Fatalf("after v2: cost=%v ok=%v, want 1.0 true", after, ok)
	}
}

func TestPricingCachedAndOutput(t *testing.T) {
	p := testPricing(t)
	at := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	cost, ok := p.Cost("fugu-max", at, 1_000_000, 500_000, 100_000, 100_000)
	if !ok {
		t.Fatal("fugu-max was not priced")
	}
	// 500k uncached * $1 + 500k cached * $0.10 + 100k output * $4.50
	const want = 0.5 + 0.05 + 0.45
	if !almostEqual(cost, want) {
		t.Fatalf("cost=%v, want %v", cost, want)
	}
}

func TestPricingUltraContextTier(t *testing.T) {
	p := testPricing(t)
	at := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)

	cheap, ok := p.Cost("fugu-ultra", at, 1_000_000, 0, 0, 100_000)
	if !ok || !almostEqual(cheap, 5.0) {
		t.Fatalf("below 272K: cost=%v ok=%v, want 5.0 true", cheap, ok)
	}
	expensive, ok := p.Cost("fugu-ultra", at, 1_000_000, 0, 0, 300_000)
	if !ok || !almostEqual(expensive, 10.0) {
		t.Fatalf("above 272K: cost=%v ok=%v, want 10.0 true", expensive, ok)
	}
}

func TestPricingUnknownModel(t *testing.T) {
	p := testPricing(t)
	_, ok := p.Cost("no-such-model", time.Now(), 1_000_000, 0, 0, 0)
	if ok {
		t.Fatal("unknown model was priced")
	}
}

func TestParsePricingRejectsBadTiers(t *testing.T) {
	_, err := parsePricing([]byte(`{"models":[{"id":"x","tiers":[]}]}`), "test")
	if err == nil {
		t.Fatal("expected an error for a model with no tiers")
	}
}
