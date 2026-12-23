package main

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func tokenUsageLine(ts time.Time, context, lastOut, totalIn, totalOut, totalCached uint64) string {
	return `{"type":"token_usage","ts":` + strconv.FormatInt(ts.UnixMilli(), 10) +
		`,"context_tokens":` + strconv.FormatUint(context, 10) +
		`,"last_output_tokens":` + strconv.FormatUint(lastOut, 10) +
		`,"total_input_tokens":` + strconv.FormatUint(totalIn, 10) +
		`,"total_output_tokens":` + strconv.FormatUint(totalOut, 10) +
		`,"total_cached_input_tokens":` + strconv.FormatUint(totalCached, 10) + "}\n"
}

func writeTestTranscript(t *testing.T, lines ...string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "session.jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, line := range lines {
		if _, err := f.WriteString(line); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func TestParseTranscriptDeltasAndReset(t *testing.T) {
	t1 := time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Minute)
	t3 := t1.Add(2 * time.Minute)
	t4 := t1.Add(3 * time.Minute)

	path := writeTestTranscript(t,
		`{"type":"message","ts":1,"role":"assistant","content":"ignored"}`+"\n",
		tokenUsageLine(t1, 100, 20, 100, 50, 20),
		tokenUsageLine(t2, 100, 20, 150, 80, 40),
		// A resumed process resets the cumulative counters.
		tokenUsageLine(t3, 10, 2, 10, 5, 2),
		tokenUsageLine(t4, 20, 4, 30, 10, 6),
	)

	p := testPricing(t)
	meta := SessionMeta{ID: "s1", Project: "/tmp/p", Model: "fugu-max"}
	records, warnings, err := parseTranscript(path, meta, p)
	if err != nil {
		t.Fatalf("parseTranscript: %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings: %v", warnings)
	}
	if len(records) != 4 {
		t.Fatalf("records=%d, want 4", len(records))
	}

	want := []struct {
		input, cached, output uint64
	}{
		{100, 20, 50},
		{50, 20, 30},
		{10, 2, 5},
		{20, 4, 5},
	}
	for i, w := range want {
		r := records[i]
		if r.InputTokens != w.input || r.CachedInputTokens != w.cached || r.OutputTokens != w.output {
			t.Errorf("record %d = (%d,%d,%d), want (%d,%d,%d)", i, r.InputTokens, r.CachedInputTokens, r.OutputTokens, w.input, w.cached, w.output)
		}
		if !r.Priced {
			t.Errorf("record %d was not priced", i)
		}
	}
}

func TestParseTranscriptSkipsMalformedTokenLine(t *testing.T) {
	path := writeTestTranscript(t,
		`{"type":"token_usage","ts":1,"total_input_tokens":`+"\n",
		tokenUsageLine(time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC), 10, 1, 10, 5, 0),
	)
	p := testPricing(t)
	records, warnings, err := parseTranscript(path, SessionMeta{ID: "s", Project: "/tmp/p", Model: "fugu-max"}, p)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 {
		t.Fatalf("records=%d, want 1", len(records))
	}
	if len(warnings) == 0 {
		t.Fatal("expected a warning for the malformed token_usage line")
	}
}
