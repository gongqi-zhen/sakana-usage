package main

import (
	"path/filepath"
	"sort"
	"time"
)

// TokenTotals is the aggregated token/cost view used by every report.
type TokenTotals struct {
	InputTokens       uint64  `json:"input_tokens"`
	CachedInputTokens uint64  `json:"cached_input_tokens"`
	OutputTokens      uint64  `json:"output_tokens"`
	TotalTokens       uint64  `json:"total_tokens"`
	CostUSD           float64 `json:"cost_usd"`
	UnpricedTokens    uint64  `json:"unpriced_tokens,omitempty"`
	Sessions          int     `json:"sessions"`
}

type totalsBuilder struct {
	input    uint64
	cached   uint64
	output   uint64
	unpriced uint64
	cost     float64
	sessions map[string]struct{}
}

func (b *totalsBuilder) add(r UsageRecord) {
	b.input += r.InputTokens
	b.cached += r.CachedInputTokens
	b.output += r.OutputTokens
	if r.Priced {
		b.cost += r.CostUSD
	} else {
		b.unpriced += r.InputTokens + r.OutputTokens
	}
	if b.sessions == nil {
		b.sessions = make(map[string]struct{})
	}
	b.sessions[r.SessionID] = struct{}{}
}

func (b *totalsBuilder) totals() TokenTotals {
	return TokenTotals{
		InputTokens:       b.input,
		CachedInputTokens: b.cached,
		OutputTokens:      b.output,
		TotalTokens:       b.input + b.output,
		CostUSD:           b.cost,
		UnpricedTokens:    b.unpriced,
		Sessions:          len(b.sessions),
	}
}

type dateFilter struct {
	since time.Time // inclusive; zero means no lower bound
	until time.Time // exclusive; zero means no upper bound
}

func (f dateFilter) matches(t time.Time) bool {
	if !f.since.IsZero() && t.Before(f.since) {
		return false
	}
	if !f.until.IsZero() && !t.Before(f.until) {
		return false
	}
	return true
}

func filterRecords(records []UsageRecord, f dateFilter) []UsageRecord {
	out := make([]UsageRecord, 0, len(records))
	for _, r := range records {
		if f.matches(r.Timestamp) {
			out = append(out, r)
		}
	}
	return out
}

func totalsFor(records []UsageRecord, f dateFilter) TokenTotals {
	var b totalsBuilder
	for _, r := range records {
		if f.matches(r.Timestamp) {
			b.add(r)
		}
	}
	return b.totals()
}

type DailyRow struct {
	Date string `json:"date"`
	TokenTotals
}

func dailyRows(records []UsageRecord, loc *time.Location, f dateFilter) []DailyRow {
	byDay := make(map[string]*totalsBuilder)
	for _, r := range records {
		if !f.matches(r.Timestamp) {
			continue
		}
		key := r.Timestamp.In(loc).Format("2006-01-02")
		b := byDay[key]
		if b == nil {
			b = &totalsBuilder{}
			byDay[key] = b
		}
		b.add(r)
	}

	keys := make([]string, 0, len(byDay))
	for k := range byDay {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	rows := make([]DailyRow, 0, len(keys))
	for _, k := range keys {
		rows = append(rows, DailyRow{Date: k, TokenTotals: byDay[k].totals()})
	}
	return rows
}

type MonthlyRow struct {
	Month string `json:"month"`
	TokenTotals
}

func monthlyRows(records []UsageRecord, loc *time.Location, f dateFilter) []MonthlyRow {
	byMonth := make(map[string]*totalsBuilder)
	for _, r := range records {
		if !f.matches(r.Timestamp) {
			continue
		}
		key := r.Timestamp.In(loc).Format("2006-01")
		b := byMonth[key]
		if b == nil {
			b = &totalsBuilder{}
			byMonth[key] = b
		}
		b.add(r)
	}

	keys := make([]string, 0, len(byMonth))
	for k := range byMonth {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	rows := make([]MonthlyRow, 0, len(keys))
	for _, k := range keys {
		rows = append(rows, MonthlyRow{Month: k, TokenTotals: byMonth[k].totals()})
	}
	return rows
}

type SessionRow struct {
	ID        string    `json:"id"`
	Name      string    `json:"name,omitempty"`
	Title     string    `json:"title,omitempty"`
	Project   string    `json:"project"`
	UIKind    string    `json:"ui_kind,omitempty"`
	Model     string    `json:"model"`
	FirstUsed time.Time `json:"first_used"`
	LastUsed  time.Time `json:"last_used"`
	TokenTotals
}

type sessionAcc struct {
	meta  *SessionMeta
	model string
	first time.Time
	last  time.Time
	b     totalsBuilder
}

func sessionRows(metas []SessionMeta, records []UsageRecord, f dateFilter, limit int) []SessionRow {
	metaByID := make(map[string]*SessionMeta, len(metas))
	for i := range metas {
		metaByID[metas[i].ID] = &metas[i]
	}

	byID := make(map[string]*sessionAcc)
	for _, r := range records {
		if !f.matches(r.Timestamp) {
			continue
		}
		acc := byID[r.SessionID]
		if acc == nil {
			acc = &sessionAcc{meta: metaByID[r.SessionID]}
			byID[r.SessionID] = acc
		}
		if acc.model == "" {
			acc.model = r.Model
		}
		acc.b.add(r)
		if acc.first.IsZero() || r.Timestamp.Before(acc.first) {
			acc.first = r.Timestamp
		}
		if acc.last.IsZero() || r.Timestamp.After(acc.last) {
			acc.last = r.Timestamp
		}
	}

	rows := make([]SessionRow, 0, len(byID))
	for id, acc := range byID {
		row := SessionRow{
			ID:          id,
			Model:       acc.model,
			FirstUsed:   acc.first,
			LastUsed:    acc.last,
			TokenTotals: acc.b.totals(),
		}
		if acc.meta != nil {
			row.Name = acc.meta.Name
			row.Title = acc.meta.Title
			row.Project = acc.meta.Project
			row.UIKind = acc.meta.UIKind
			if acc.meta.Model != "" {
				row.Model = acc.meta.Model
			}
		}
		rows = append(rows, row)
	}

	sort.Slice(rows, func(i, j int) bool {
		if !rows[i].LastUsed.Equal(rows[j].LastUsed) {
			return rows[i].LastUsed.After(rows[j].LastUsed)
		}
		return rows[i].ID < rows[j].ID
	})
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	return rows
}

type SummaryPeriod struct {
	Name  string `json:"name"`
	Since string `json:"since,omitempty"`
	Until string `json:"until,omitempty"`
	TokenTotals
}

func startOfDay(t time.Time, loc *time.Location) time.Time {
	lt := t.In(loc)
	return time.Date(lt.Year(), lt.Month(), lt.Day(), 0, 0, 0, 0, loc)
}

func buildSummaryPeriods(records []UsageRecord, now time.Time, loc *time.Location) []SummaryPeriod {
	today := startOfDay(now, loc)
	day := func(n int) time.Time { return today.AddDate(0, 0, n) }

	type periodDef struct {
		name  string
		since time.Time
		until time.Time
	}
	defs := []periodDef{
		{name: "Today", since: today, until: day(1)},
		{name: "Last 7 days", since: day(-6), until: day(1)},
		{name: "Last 30 days", since: day(-29), until: day(1)},
		{name: "All time"},
	}

	periods := make([]SummaryPeriod, 0, len(defs))
	for _, d := range defs {
		f := dateFilter{since: d.since, until: d.until}
		p := SummaryPeriod{Name: d.name, TokenTotals: totalsFor(records, f)}
		if !d.since.IsZero() {
			p.Since = d.since.In(loc).Format("2006-01-02")
			p.Until = d.until.AddDate(0, 0, -1).In(loc).Format("2006-01-02")
		}
		periods = append(periods, p)
	}
	return periods
}

func projectBase(project string) string {
	if project == "" {
		return ""
	}
	return filepath.Base(project)
}
