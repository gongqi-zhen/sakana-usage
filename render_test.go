package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestFormatHelpers(t *testing.T) {
	ints := map[uint64]string{
		0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567",
	}
	for in, want := range ints {
		if got := formatInt(in); got != want {
			t.Errorf("formatInt(%d)=%q, want %q", in, got, want)
		}
	}
	if got := formatCost(0.1234, false); got != "$0.1234" {
		t.Errorf("formatCost=%q", got)
	}
	if got := formatCost(0.1234, true); got != "$0.1234*" {
		t.Errorf("formatCost unpriced=%q", got)
	}
	usd := map[int64]string{
		0: "$0.00", 1234567: "$1.23", -10000: "-$0.01",
	}
	for in, want := range usd {
		if got := formatMicroUSD(in); got != want {
			t.Errorf("formatMicroUSD(%d)=%q, want %q", in, got, want)
		}
	}
}
func TestTruncateAndDurationHelpers(t *testing.T) {
	if got := truncateRunes("abcdef", 3); got != "ab…" {
		t.Errorf("truncate=%q", got)
	}
	if got := truncateRunes("日本語テスト", 4); got != "日本語…" {
		t.Errorf("truncate Japanese=%q", got)
	}
	if got := truncateRunes("abc", 1); got != "…" {
		t.Errorf("truncate max1=%q", got)
	}
	if got := truncateRunes("abc", 0); got != "abc" {
		t.Errorf("truncate max0=%q", got)
	}
	durations := map[time.Duration]string{
		30 * time.Minute:             "30m",
		2*time.Hour + 14*time.Minute: "2h 14m",
		3*24*time.Hour + 4*time.Hour: "3d 4h",
	}
	for in, want := range durations {
		if got := formatTimeLeft(in); got != want {
			t.Errorf("formatTimeLeft(%v)=%q, want %q", in, got, want)
		}
	}
	modes := map[string]string{
		"subscription":                 "Subscription",
		"subscription_then_payasyougo": "Subscription, then pay-as-you-go",
		"payasyougo":                   "Pay-as-you-go",
		"postpaid_invoice":             "Postpaid invoice",
		"":                             "Unknown",
		"x":                            "x",
	}
	for in, want := range modes {
		if got := billingModeLabel(in); got != want {
			t.Errorf("billingModeLabel(%q)=%q, want %q", in, got, want)
		}
	}
}

func TestFormatReset(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	future := now.Add(2*time.Hour + 14*time.Minute)
	if got := formatReset(future, loc, now); !strings.Contains(got, "resets in 2h 14m") || !strings.Contains(got, "(") {
		t.Fatalf("future reset=%q", got)
	}
	past := now.Add(-time.Minute)
	if got := formatReset(past, loc, now); !strings.HasPrefix(got, "resets ") || strings.Contains(got, "in ") {
		t.Fatalf("past reset=%q", got)
	}
}

func TestRenderQuota(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	reset := now.Add(2*time.Hour + 14*time.Minute)
	q := &Quota{
		BillingMode: "subscription",
		WindowUsage: &TimedLimit{UsagePercent: 25, ResetAt: &reset},
		WeeklyUsage: &TimedLimit{UsagePercent: 0.2},
		PayAsYouGo:  &PaygUsage{AvailableAmountMicroUSD: -10000},
	}
	var buf bytes.Buffer
	renderQuota(&buf, "  ", q, loc, now)
	got := buf.String()
	for _, want := range []string{"Plan: Subscription", "Window", "25%", "Week", "<1%", "Balance: -$0.01", "resets in 2h 14m"} {
		if !strings.Contains(got, want) {
			t.Fatalf("quota output missing %q:\n%s", want, got)
		}
	}
	buf.Reset()
	renderQuota(&buf, "", &Quota{}, loc, now)
	if !strings.Contains(buf.String(), "(no quota data)") {
		t.Fatalf("empty quota=%q", buf.String())
	}
	buf.Reset()
	renderQuota(&buf, "", nil, loc, now)
	if !strings.Contains(buf.String(), "(no quota data)") {
		t.Fatalf("nil quota=%q", buf.String())
	}
}

func TestRenderSummary(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s := &SummaryOutput{
		PricingOrigin: "embedded default",
		PricingSource: "https://example.test/pricing",
		QuotaSkipped:  true,
		Periods: []SummaryPeriod{
			{Name: "Today", TokenTotals: TokenTotals{InputTokens: 1000, CachedInputTokens: 100, OutputTokens: 200, TotalTokens: 1200, CostUSD: 0.12, Sessions: 1}},
			{Name: "All time", TokenTotals: TokenTotals{InputTokens: 2000, CachedInputTokens: 200, OutputTokens: 400, TotalTokens: 2400, CostUSD: 0.24, UnpricedTokens: 5, Sessions: 2}},
		},
	}
	var buf bytes.Buffer
	renderSummary(&buf, s, loc, now)
	got := buf.String()
	for _, want := range []string{"Sakana Usage", "skipped (--no-quota)", "Today", "All time", "$0.1200", "* includes tokens", "Pricing: embedded default"} {
		if !strings.Contains(got, want) {
			t.Fatalf("summary missing %q:\n%s", want, got)
		}
	}

	s.QuotaSkipped = false
	s.Quota = &Quota{BillingMode: "subscription", WindowUsage: &TimedLimit{UsagePercent: 10}}
	buf.Reset()
	renderSummary(&buf, s, loc, now)
	if !strings.Contains(buf.String(), "Plan: Subscription") {
		t.Fatalf("summary quota=%q", buf.String())
	}
	s.Quota = nil
	s.QuotaError = "boom"
	buf.Reset()
	renderSummary(&buf, s, loc, now)
	if !strings.Contains(buf.String(), "unavailable: boom") {
		t.Fatalf("summary quota error=%q", buf.String())
	}
}

func TestRenderDailyMonthly(t *testing.T) {
	var buf bytes.Buffer
	renderDaily(&buf, &DailyOutput{})
	if !strings.Contains(buf.String(), "No usage found.") {
		t.Fatalf("empty daily=%q", buf.String())
	}
	buf.Reset()
	renderMonthly(&buf, &MonthlyOutput{})
	if !strings.Contains(buf.String(), "No usage found.") {
		t.Fatalf("empty monthly=%q", buf.String())
	}

	d := &DailyOutput{
		Rows:  []DailyRow{{Date: "2026-12-22", TokenTotals: TokenTotals{InputTokens: 1000, CachedInputTokens: 100, OutputTokens: 200, TotalTokens: 1200, CostUSD: 0.1234, Sessions: 1}}},
		Total: TokenTotals{InputTokens: 1000, CachedInputTokens: 100, OutputTokens: 200, TotalTokens: 1200, CostUSD: 0.1234, Sessions: 1},
	}
	buf.Reset()
	renderDaily(&buf, d)
	if got := buf.String(); !strings.Contains(got, "2026-12-22") || !strings.Contains(got, "Total") || !strings.Contains(got, "1,000") {
		t.Fatalf("daily=%q", got)
	}

	m := &MonthlyOutput{
		Rows:  []MonthlyRow{{Month: "2026-12", TokenTotals: TokenTotals{InputTokens: 1000, OutputTokens: 200, TotalTokens: 1200, CostUSD: 0.1234, Sessions: 1}}},
		Total: TokenTotals{InputTokens: 1000, OutputTokens: 200, TotalTokens: 1200, CostUSD: 0.1234, Sessions: 1},
	}
	buf.Reset()
	renderMonthly(&buf, m)
	if got := buf.String(); !strings.Contains(got, "2026-12") || !strings.Contains(got, "Total") {
		t.Fatalf("monthly=%q", got)
	}
}

func TestRenderSessions(t *testing.T) {
	loc := time.UTC
	var buf bytes.Buffer
	renderSessions(&buf, &SessionOutput{}, loc)
	if !strings.Contains(buf.String(), "No sessions found.") {
		t.Fatalf("empty sessions=%q", buf.String())
	}
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s := &SessionOutput{Rows: []SessionRow{
		{ID: "s1", Name: "名前", Project: "/tmp/project1", Model: "fugu-max", LastUsed: now, TokenTotals: TokenTotals{InputTokens: 1000, OutputTokens: 200, CostUSD: 0.1, Sessions: 1}},
		{ID: "s2", Title: "タイトル", Project: "/tmp/project2", Model: "fugu-max", LastUsed: now, TokenTotals: TokenTotals{InputTokens: 10, OutputTokens: 2, CostUSD: 0.01, Sessions: 1}},
		{ID: "s3", Project: "/tmp/project3", Model: "fugu-max", LastUsed: now, TokenTotals: TokenTotals{InputTokens: 1, OutputTokens: 0, CostUSD: 0.0, Sessions: 1}},
	}}
	buf.Reset()
	renderSessions(&buf, s, loc)
	got := buf.String()
	for _, want := range []string{"名前", "タイトル", "s3", "project1", "1,000"} {
		if !strings.Contains(got, want) {
			t.Fatalf("sessions missing %q:\n%s", want, got)
		}
	}
}

func TestRenderPricingAndDoctor(t *testing.T) {
	var buf bytes.Buffer
	renderPricing(&buf, testPricing(t))
	got := buf.String()
	for _, want := range []string{"fugu-ultra-v2.0", "<=272,000", ">272,000", "sakana-namazu-v1.0"} {
		if !strings.Contains(got, want) {
			t.Fatalf("pricing missing %q:\n%s", want, got)
		}
	}
	buf.Reset()
	renderDoctor(&buf, &DoctorOutput{
		Version: "0.1.0", SakanaHome: "/home/u/.sakana", SessionsDB: "/home/u/.sakana/sessions.db",
		SQLite3Path: "/usr/bin/sqlite3", Sessions: 2, TranscriptsFound: 1, TranscriptsMissing: 1,
		UsageRecords: 3, PricingOrigin: "embedded default", BaseURL: "https://api.sakana.ai/v1",
		Timezone: "Asia/Tokyo", APIKey: "found (env)", Warnings: []string{"warn"},
	})
	got = buf.String()
	for _, want := range []string{"sakana-usage 0.1.0", "sessions.db:", "sessions: 2", "usage events: 3", "warning: warn"} {
		if !strings.Contains(got, want) {
			t.Fatalf("doctor missing %q:\n%s", want, got)
		}
	}
}

func TestWriteJSON(t *testing.T) {
	var buf bytes.Buffer
	if err := writeJSON(&buf, map[string]string{"x": "<tag>", "y": "日本語"}); err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	if !strings.Contains(got, "\"x\": \"<tag>\"") || !strings.Contains(got, "日本語") {
		t.Fatalf("json=%q", got)
	}
}
