package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func requireSQLite3(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 not found")
	}
}

func sqlQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func runSQLite(t *testing.T, dbPath, sql string) {
	t.Helper()
	cmd := exec.Command("sqlite3", dbPath, sql)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlite3: %v\n%s", err, out)
	}
}

func TestLoadLocalUsageAndReportCommands(t *testing.T) {
	requireSQLite3(t)
	isolateCLIEnv(t)
	root := t.TempDir()
	home := filepath.Join(root, "sakana-home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	project1 := filepath.Join(root, "project-one")
	project2 := filepath.Join(root, "project-two")
	transcriptDir := filepath.Join(project1, ".sakana", "sessions")
	if err := os.MkdirAll(transcriptDir, 0o755); err != nil {
		t.Fatal(err)
	}

	t1 := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	transcript := tokenUsageLine(t1, 1000, 200, 1000, 200, 500) +
		tokenUsageLine(t2, 800, 100, 1500, 300, 900)
	if err := os.WriteFile(filepath.Join(transcriptDir, "s1.jsonl"), []byte(transcript), 0o600); err != nil {
		t.Fatal(err)
	}

	created := t1.UnixMilli()
	updated := t2.UnixMilli()
	sql := fmt.Sprintf(`
CREATE TABLE sessions (
  id TEXT PRIMARY KEY,
  project TEXT NOT NULL,
  ui_kind TEXT,
  title TEXT NOT NULL DEFAULT '',
  name TEXT,
  model TEXT NOT NULL DEFAULT '',
  reasoning_effort TEXT NOT NULL DEFAULT '',
  turns INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  name_is_manual INTEGER NOT NULL DEFAULT 0
);
INSERT INTO sessions (id, project, ui_kind, title, name, model, reasoning_effort, turns, created_at, updated_at, name_is_manual)
VALUES ('s1', %s, 'cli', 'title', 'テストセッション', 'fugu-max', 'high', 2, %d, %d, 0);
INSERT INTO sessions (id, project, ui_kind, title, name, model, reasoning_effort, turns, created_at, updated_at, name_is_manual)
VALUES ('s2', %s, 'cli', 'no transcript', NULL, 'fugu-max', 'high', 0, %d, %d, 0);
`, sqlQuote(project1), created, updated, sqlQuote(project2), created, updated)
	runSQLite(t, filepath.Join(home, "sessions.db"), sql)

	metas, records, warnings, err := loadLocalUsage(home, testPricing(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(metas) != 2 || len(records) != 2 || len(warnings) != 0 {
		t.Fatalf("metas=%d records=%d warnings=%v", len(metas), len(records), warnings)
	}
	rows := sessionRows(metas, records, dateFilter{}, 10)
	if len(rows) != 1 || rows[0].Name != "テストセッション" || rows[0].Model != "fugu-max" {
		t.Fatalf("sessionRows=%+v", rows)
	}
	if rows[0].InputTokens != 1500 || rows[0].CachedInputTokens != 900 || rows[0].OutputTokens != 300 {
		t.Fatalf("session totals=%+v", rows[0].TokenTotals)
	}

	out, _, err := runCLI(t, "--sakana-home", home, "--tz", "UTC", "--json", "daily")
	if err != nil {
		t.Fatal(err)
	}
	var daily DailyOutput
	if err := json.Unmarshal([]byte(out), &daily); err != nil {
		t.Fatalf("daily json: %v\n%s", err, out)
	}
	if len(daily.Rows) != 1 || daily.Rows[0].Date != "2026-12-22" {
		t.Fatalf("daily rows=%+v", daily.Rows)
	}
	if daily.Total.InputTokens != 1500 || daily.Total.CachedInputTokens != 900 || daily.Total.OutputTokens != 300 {
		t.Fatalf("daily total=%+v", daily.Total)
	}
	if !almostEqual(daily.Total.CostUSD, 0.00204) {
		t.Fatalf("daily cost=%v, want 0.00204", daily.Total.CostUSD)
	}

	out, _, err = runCLI(t, "--sakana-home", home, "--tz", "UTC", "monthly")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "2026-12") || !strings.Contains(out, "Total") {
		t.Fatalf("monthly output=%q", out)
	}

	out, _, err = runCLI(t, "--sakana-home", home, "--tz", "UTC", "--json", "session", "--limit", "5")
	if err != nil {
		t.Fatal(err)
	}
	var sessions SessionOutput
	if err := json.Unmarshal([]byte(out), &sessions); err != nil {
		t.Fatalf("session json: %v\n%s", err, out)
	}
	if len(sessions.Rows) != 1 || sessions.Rows[0].Name != "テストセッション" {
		t.Fatalf("sessions=%+v", sessions.Rows)
	}

	out, _, err = runCLI(t, "--sakana-home", home, "--no-keychain", "--json", "doctor")
	if err != nil {
		t.Fatal(err)
	}
	var doctor DoctorOutput
	if err := json.Unmarshal([]byte(out), &doctor); err != nil {
		t.Fatalf("doctor json: %v\n%s", err, out)
	}
	if doctor.Sessions != 2 || doctor.TranscriptsFound != 1 || doctor.TranscriptsMissing != 1 || doctor.UsageRecords != 2 {
		t.Fatalf("doctor=%+v", doctor)
	}
}

func TestLoadLocalUsageMissingDB(t *testing.T) {
	metas, records, warnings, err := loadLocalUsage(t.TempDir(), testPricing(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(metas) != 0 || len(records) != 0 {
		t.Fatalf("metas=%d records=%d", len(metas), len(records))
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "sessions.db not found") {
		t.Fatalf("warnings=%v", warnings)
	}
}
