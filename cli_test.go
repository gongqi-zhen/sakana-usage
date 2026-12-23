package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func runCLI(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	var out, errOut bytes.Buffer
	err := run(args, &out, &errOut)
	return out.String(), errOut.String(), err
}

func isolateCLIEnv(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("SAKANA_HOME", home)
	t.Setenv("SAKANA_API_KEY", "")
	t.Setenv("SAKANA_USAGE_PRICING", "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	return home
}

func TestRunVersionHelpAndUnknownCommand(t *testing.T) {
	isolateCLIEnv(t)
	out, _, err := runCLI(t, "--version")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "sakana-usage ") {
		t.Fatalf("version output=%q", out)
	}
	for _, arg := range []string{"help", "--help", "-h"} {
		out, _, err = runCLI(t, arg)
		if err != nil {
			t.Fatalf("%s: %v", arg, err)
		}
		if !strings.Contains(out, "Usage:") {
			t.Fatalf("%s output=%q", arg, out)
		}
	}
	if _, _, err := runCLI(t, "nope"); err == nil {
		t.Fatal("unknown command should fail")
	}
}

func TestRunSummaryNoQuotaEmptyHome(t *testing.T) {
	isolateCLIEnv(t)
	out, errOut, err := runCLI(t, "--no-quota")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "skipped (--no-quota)") || !strings.Contains(out, "Local usage") {
		t.Fatalf("summary output=%q", out)
	}
	if !strings.Contains(errOut, "sessions.db not found") {
		t.Fatalf("stderr=%q", errOut)
	}

	out, errOut, err = runCLI(t, "--no-quota", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var got SummaryOutput
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	if !got.QuotaSkipped || len(got.Periods) != 4 {
		t.Fatalf("summary json=%+v", got)
	}
	if !strings.Contains(errOut, "sessions.db not found") {
		t.Fatalf("stderr=%q", errOut)
	}
}

func TestRunEmptyCommandsAndDoctor(t *testing.T) {
	isolateCLIEnv(t)
	out, _, err := runCLI(t, "daily")
	if err != nil || !strings.Contains(out, "No usage found.") {
		t.Fatalf("daily out=%q err=%v", out, err)
	}
	out, _, err = runCLI(t, "monthly")
	if err != nil || !strings.Contains(out, "No usage found.") {
		t.Fatalf("monthly out=%q err=%v", out, err)
	}
	out, _, err = runCLI(t, "session")
	if err != nil || !strings.Contains(out, "No sessions found.") {
		t.Fatalf("session out=%q err=%v", out, err)
	}
	out, _, err = runCLI(t, "--no-keychain", "doctor")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"sessions.db:", "not found", "api key: not found"} {
		if !strings.Contains(out, want) {
			t.Fatalf("doctor output missing %q:\n%s", want, out)
		}
	}
	out, _, err = runCLI(t, "--no-keychain", "--json", "doctor")
	if err != nil {
		t.Fatal(err)
	}
	var doc DoctorOutput
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("doctor json: %v\n%s", err, out)
	}
	if doc.SessionsDBExists {
		t.Fatal("doctor sessions_db_exists=true for an empty home")
	}
}

func TestRunInvalidInputs(t *testing.T) {
	isolateCLIEnv(t)
	cases := [][]string{
		{"daily", "--since", "2026/12/01"},
		{"daily", "--until", "2026-13-01"},
		{"daily", "--since", "2026-12-02", "--until", "2026-12-01"},
		{"daily", "extra"},
		{"monthly", "extra"},
		{"session", "--limit", "-1"},
		{"summary", "extra"},
		{"--pricing"},
	}
	for _, args := range cases {
		if _, _, err := runCLI(t, args...); err == nil {
			t.Errorf("run(%v) should fail", args)
		}
	}
}

func TestRunPricingCommand(t *testing.T) {
	isolateCLIEnv(t)
	out, _, err := runCLI(t, "pricing")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"fugu-max-v2.0", "<=272,000", ">272,000"} {
		if !strings.Contains(out, want) {
			t.Fatalf("pricing output missing %q:\n%s", want, out)
		}
	}
	out, _, err = runCLI(t, "--json", "pricing")
	if err != nil {
		t.Fatal(err)
	}
	var p PricingOutput
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatalf("pricing json: %v\n%s", err, out)
	}
	if p.Origin != "embedded default" || len(p.Config.Models) == 0 {
		t.Fatalf("pricing json=%+v", p)
	}
	if _, _, err := runCLI(t, "--pricing", filepath.Join(t.TempDir(), "missing.json"), "pricing"); err == nil {
		t.Fatal("missing pricing file should fail")
	}
}

func TestQuotaCommandsWithMockServer(t *testing.T) {
	isolateCLIEnv(t)
	t.Setenv("SAKANA_API_KEY", "test-key")
	reset := time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/usage" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"billing_mode":"subscription","window_usage":{"usage_percent":25,"reset_at":"%s"},"weekly_usage":{"usage_percent":10},"pay_as_you_go":{"available_amount_micro_usd":-10000}}`, reset.Format(time.RFC3339))
	}))
	defer server.Close()

	out, _, err := runCLI(t, "--base-url", server.URL, "--json", "quota")
	if err != nil {
		t.Fatal(err)
	}
	var qo QuotaOutput
	if err := json.Unmarshal([]byte(out), &qo); err != nil {
		t.Fatalf("quota json: %v\n%s", err, out)
	}
	if qo.Quota == nil || qo.Quota.WindowUsage == nil || qo.Quota.WindowUsage.UsagePercent != 25 {
		t.Fatalf("quota json=%+v", qo)
	}
	if qo.APIKeySource != "env SAKANA_API_KEY" {
		t.Fatalf("api key source=%q", qo.APIKeySource)
	}

	out, _, err = runCLI(t, "--base-url", server.URL, "quota")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Plan: Subscription", "Window", "Week", "Balance: -$0.01"} {
		if !strings.Contains(out, want) {
			t.Fatalf("quota text missing %q:\n%s", want, out)
		}
	}

	out, _, err = runCLI(t, "--base-url", server.URL, "--json", "summary")
	if err != nil {
		t.Fatal(err)
	}
	var summary SummaryOutput
	if err := json.Unmarshal([]byte(out), &summary); err != nil {
		t.Fatalf("summary json: %v\n%s", err, out)
	}
	if summary.Quota == nil || summary.QuotaError != "" {
		t.Fatalf("summary quota=%+v error=%q", summary.Quota, summary.QuotaError)
	}
}

func TestQuotaCommandWithoutKey(t *testing.T) {
	isolateCLIEnv(t)
	if _, _, err := runCLI(t, "--no-keychain", "quota"); err == nil {
		t.Fatal("quota without an API key should fail")
	}
}

func TestParseGlobalArgs(t *testing.T) {
	var cfg appConfig
	rest, err := parseGlobalArgs([]string{
		"--json", "daily", "--pricing=/tmp/p", "--sakana-home", "/tmp/h",
		"--tz", "Asia/Tokyo", "--base-url=http://example", "--no-quota",
		"--no-keychain", "--version",
	}, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(rest) != 1 || rest[0] != "daily" {
		t.Fatalf("rest=%v", rest)
	}
	if !cfg.jsonOut || !cfg.noQuota || !cfg.noKeychain || !cfg.showVersion {
		t.Fatalf("bool flags not set: %+v", cfg)
	}
	if cfg.pricingPath != "/tmp/p" || cfg.sakanaHome != "/tmp/h" || cfg.tz != "Asia/Tokyo" || cfg.baseURL != "http://example" {
		t.Fatalf("value flags=%+v", cfg)
	}
	if _, err := parseGlobalArgs([]string{"--tz"}, &appConfig{}); err == nil {
		t.Fatal("missing flag value should fail")
	}
}

func TestParseDateRange(t *testing.T) {
	loc := time.FixedZone("JST", 9*60*60)
	f, err := parseDateRange("2026-12-01", "2026-12-02", loc)
	if err != nil {
		t.Fatal(err)
	}
	if !f.since.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, loc)) {
		t.Fatalf("since=%v", f.since)
	}
	if !f.until.Equal(time.Date(2026, 12, 3, 0, 0, 0, 0, loc)) {
		t.Fatalf("until=%v", f.until)
	}
	if _, err := parseDateRange("bad", "", loc); err == nil {
		t.Fatal("bad since should fail")
	}
	if _, err := parseDateRange("", "bad", loc); err == nil {
		t.Fatal("bad until should fail")
	}
	if _, err := parseDateRange("2026-12-02", "2026-12-01", loc); err == nil {
		t.Fatal("since after until should fail")
	}
}

func TestLoadLocationAndTimezoneName(t *testing.T) {
	loc, err := loadLocation("Asia/Tokyo")
	if err != nil || loc.String() != "Asia/Tokyo" {
		t.Fatalf("loc=%v err=%v", loc, err)
	}
	if _, err := loadLocation("No/Such_Zone"); err == nil {
		t.Fatal("invalid timezone should fail")
	}
	if loc, err := loadLocation(""); err != nil || loc != time.Local {
		t.Fatalf("empty timezone: loc=%v err=%v", loc, err)
	}
	if got := timezoneName(time.UTC); got != "UTC" {
		t.Fatalf("timezoneName(UTC)=%q", got)
	}
}

func TestPrintWarnings(t *testing.T) {
	var buf bytes.Buffer
	printWarnings(&buf, []string{"one", "two"})
	if buf.String() != "warning: one\nwarning: two\n" {
		t.Fatalf("warnings=%q", buf.String())
	}
}
