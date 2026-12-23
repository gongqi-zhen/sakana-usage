package main

import (
	"testing"
	"time"
)

func testRecord(sessionID string, ts time.Time, input, cached, output uint64, cost float64, priced bool) UsageRecord {
	return UsageRecord{
		SessionID:         sessionID,
		Project:           "/tmp/project-" + sessionID,
		Model:             "fugu-max",
		Timestamp:         ts,
		InputTokens:       input,
		CachedInputTokens: cached,
		OutputTokens:      output,
		CostUSD:           cost,
		Priced:            priced,
	}
}

func TestDailyRowsAndFilter(t *testing.T) {
	loc := time.FixedZone("JST", 9*60*60)
	records := []UsageRecord{
		testRecord("a", time.Date(2026, 12, 22, 10, 0, 0, 0, loc), 100, 20, 10, 0.1, true),
		testRecord("a", time.Date(2026, 12, 22, 23, 59, 0, 0, loc), 200, 100, 20, 0.2, true),
		testRecord("b", time.Date(2026, 12, 23, 0, 1, 0, 0, loc), 300, 0, 30, 0.3, true),
	}
	rows := dailyRows(records, loc, dateFilter{})
	if len(rows) != 2 {
		t.Fatalf("rows=%d, want 2", len(rows))
	}
	if rows[0].Date != "2026-12-22" || rows[0].InputTokens != 300 || rows[0].Sessions != 1 {
		t.Fatalf("row0=%+v", rows[0])
	}
	if rows[1].Date != "2026-12-23" || rows[1].Sessions != 1 {
		t.Fatalf("row1=%+v", rows[1])
	}

	filtered := dailyRows(records, loc, dateFilter{since: time.Date(2026, 12, 23, 0, 0, 0, 0, loc)})
	if len(filtered) != 1 || filtered[0].Date != "2026-12-23" {
		t.Fatalf("filtered=%+v", filtered)
	}
}

func TestTotalsCountsUnpricedTokens(t *testing.T) {
	now := time.Now()
	records := []UsageRecord{
		testRecord("a", now, 100, 50, 20, 0.5, true),
		testRecord("b", now, 200, 0, 30, 0, false),
	}
	got := totalsFor(records, dateFilter{})
	if got.InputTokens != 300 || got.CachedInputTokens != 50 || got.OutputTokens != 50 {
		t.Fatalf("totals=%+v", got)
	}
	if got.TotalTokens != 350 {
		t.Fatalf("total_tokens=%d, want 350", got.TotalTokens)
	}
	if got.CostUSD != 0.5 {
		t.Fatalf("cost=%v, want 0.5", got.CostUSD)
	}
	if got.UnpricedTokens != 230 {
		t.Fatalf("unpriced=%d, want 230", got.UnpricedTokens)
	}
	if got.Sessions != 2 {
		t.Fatalf("sessions=%d, want 2", got.Sessions)
	}
}

func TestSummaryPeriods(t *testing.T) {
	loc := time.FixedZone("JST", 9*60*60)
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, loc)
	records := []UsageRecord{
		testRecord("a", time.Date(2026, 12, 23, 1, 0, 0, 0, loc), 10, 0, 1, 0.1, true),
		testRecord("b", time.Date(2026, 12, 17, 1, 0, 0, 0, loc), 20, 0, 2, 0.2, true),
		testRecord("c", time.Date(2026, 11, 1, 1, 0, 0, 0, loc), 30, 0, 3, 0.3, true),
	}
	periods := buildSummaryPeriods(records, now, loc)
	got := map[string]uint64{}
	for _, p := range periods {
		got[p.Name] = p.InputTokens
	}
	if got["Today"] != 10 {
		t.Errorf("Today=%d, want 10", got["Today"])
	}
	if got["Last 7 days"] != 30 {
		t.Errorf("Last 7 days=%d, want 30", got["Last 7 days"])
	}
	if got["Last 30 days"] != 30 {
		t.Errorf("Last 30 days=%d, want 30", got["Last 30 days"])
	}
	if got["All time"] != 60 {
		t.Errorf("All time=%d, want 60", got["All time"])
	}
}

func TestSessionRowsSortAndLimit(t *testing.T) {
	loc := time.FixedZone("JST", 9*60*60)
	metas := []SessionMeta{
		{ID: "a", Project: "/tmp/a", Model: "fugu-max", Name: "first"},
		{ID: "b", Project: "/tmp/b", Model: "fugu-max", Name: "second"},
	}
	records := []UsageRecord{
		testRecord("a", time.Date(2026, 12, 22, 10, 0, 0, 0, loc), 10, 0, 1, 0.1, true),
		testRecord("b", time.Date(2026, 12, 23, 10, 0, 0, 0, loc), 20, 0, 2, 0.2, true),
	}
	rows := sessionRows(metas, records, dateFilter{}, 1)
	if len(rows) != 1 || rows[0].ID != "b" || rows[0].Name != "second" {
		t.Fatalf("rows=%+v", rows)
	}
	if rows[0].InputTokens != 20 || rows[0].Sessions != 1 {
		t.Fatalf("row=%+v", rows[0])
	}
}
