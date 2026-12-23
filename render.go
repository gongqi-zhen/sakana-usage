package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func formatInt(n uint64) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	rem := len(s) % 3
	if rem == 0 {
		rem = 3
	}
	b.WriteString(s[:rem])
	for i := rem; i < len(s); i += 3 {
		b.WriteByte(',')
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func formatCost(cost float64, unpriced bool) string {
	s := fmt.Sprintf("$%.4f", cost)
	if unpriced {
		s += "*"
	}
	return s
}

func truncateRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	rs := []rune(s)
	if max == 1 {
		return "…"
	}
	return string(rs[:max-1]) + "…"
}

// renderTable prints a simple aligned table. Width is measured in runes, which
// is fine for the ASCII-heavy report columns and keeps Japanese session names
// in the last column.
func renderTable(w io.Writer, headers []string, right []bool, rows [][]string) {
	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = utf8.RuneCountInString(h)
	}
	for _, row := range rows {
		for i, cell := range row {
			if i >= len(widths) {
				continue
			}
			if n := utf8.RuneCountInString(cell); n > widths[i] {
				widths[i] = n
			}
		}
	}

	writeRow := func(cells []string) {
		for i, cell := range cells {
			if i >= len(widths) {
				break
			}
			pad := widths[i] - utf8.RuneCountInString(cell)
			if pad < 0 {
				pad = 0
			}
			if i < len(right) && right[i] {
				fmt.Fprint(w, strings.Repeat(" ", pad), cell)
			} else {
				fmt.Fprint(w, cell, strings.Repeat(" ", pad))
			}
			if i < len(cells)-1 {
				fmt.Fprint(w, "  ")
			}
		}
		fmt.Fprintln(w)
	}

	writeRow(headers)
	sep := make([]string, len(headers))
	for i, width := range widths {
		sep[i] = strings.Repeat("-", width)
	}
	writeRow(sep)
	for _, row := range rows {
		writeRow(row)
	}
}

func billingModeLabel(mode string) string {
	switch mode {
	case "subscription":
		return "Subscription"
	case "subscription_then_payasyougo":
		return "Subscription, then pay-as-you-go"
	case "payasyougo":
		return "Pay-as-you-go"
	case "postpaid_invoice":
		return "Postpaid invoice"
	case "":
		return "Unknown"
	default:
		return mode
	}
}

func formatMicroUSD(micro int64) string {
	sign := ""
	if micro < 0 {
		sign = "-"
		micro = -micro
	}
	cents := micro / 10_000
	return fmt.Sprintf("%s$%d.%02d", sign, cents/100, cents%100)
}

func formatTimeLeft(d time.Duration) string {
	minutes := int(d / time.Minute)
	days := minutes / 1440
	hours := (minutes / 60) % 24
	mins := minutes % 60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, hours)
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, mins)
	default:
		return fmt.Sprintf("%dm", mins)
	}
}

func formatReset(at time.Time, loc *time.Location, now time.Time) string {
	clock := at.In(loc).Format("Mon 15:04")
	left := at.Sub(now)
	if left >= time.Minute {
		return fmt.Sprintf("resets in %s (%s)", formatTimeLeft(left), clock)
	}
	return fmt.Sprintf("resets %s", clock)
}

const quotaBarWidth = 20

func renderLimit(w io.Writer, prefix, name string, limit *TimedLimit, loc *time.Location, now time.Time) {
	percent := limit.UsagePercent
	if percent < 0 {
		percent = 0
	}
	share := fmt.Sprintf("%.0f%%", percent)
	if percent > 0 && percent < 0.5 {
		share = "<1%"
	}

	cells := int(math.Round(percent / 100 * quotaBarWidth))
	if cells < 0 {
		cells = 0
	}
	if cells > quotaBarWidth {
		cells = quotaBarWidth
	}
	if percent > 0 && cells == 0 {
		cells = 1
	}
	if percent < 100 && cells == quotaBarWidth {
		cells = quotaBarWidth - 1
	}
	bar := strings.Repeat("█", cells) + strings.Repeat("░", quotaBarWidth-cells)

	fmt.Fprintf(w, "%s%-7s %s %4s", prefix, name, bar, share)
	if limit.ResetAt != nil {
		fmt.Fprintf(w, "  %s", formatReset(*limit.ResetAt, loc, now))
	}
	fmt.Fprintln(w)
}

func renderQuota(w io.Writer, prefix string, q *Quota, loc *time.Location, now time.Time) {
	if q == nil {
		fmt.Fprintf(w, "%s(no quota data)\n", prefix)
		return
	}
	fmt.Fprintf(w, "%sPlan: %s\n", prefix, billingModeLabel(q.BillingMode))
	if q.WindowUsage != nil {
		renderLimit(w, prefix, "Window", q.WindowUsage, loc, now)
	}
	if q.WeeklyUsage != nil {
		renderLimit(w, prefix, "Week", q.WeeklyUsage, loc, now)
	}
	if q.PayAsYouGo != nil {
		fmt.Fprintf(w, "%sBalance: %s\n", prefix, formatMicroUSD(q.PayAsYouGo.AvailableAmountMicroUSD))
	}
	if q.WindowUsage == nil && q.WeeklyUsage == nil && q.PayAsYouGo == nil {
		fmt.Fprintf(w, "%s(no quota data)\n", prefix)
	}
}

type SummaryOutput struct {
	GeneratedAt   string          `json:"generated_at"`
	Timezone      string          `json:"timezone"`
	PricingOrigin string          `json:"pricing_origin"`
	PricingSource string          `json:"pricing_source,omitempty"`
	Currency      string          `json:"currency"`
	Quota         *Quota          `json:"quota,omitempty"`
	QuotaError    string          `json:"quota_error,omitempty"`
	QuotaSkipped  bool            `json:"quota_skipped,omitempty"`
	Periods       []SummaryPeriod `json:"periods"`
}

func renderSummary(w io.Writer, s *SummaryOutput, loc *time.Location, now time.Time) {
	fmt.Fprintf(w, "Sakana Usage (%s)\n\n", now.In(loc).Format("2006-01-02 15:04 MST"))

	fmt.Fprintln(w, "Subscription quota")
	switch {
	case s.QuotaSkipped:
		fmt.Fprintln(w, "  skipped (--no-quota)")
	case s.Quota != nil:
		renderQuota(w, "  ", s.Quota, loc, now)
	case s.QuotaError != "":
		fmt.Fprintf(w, "  unavailable: %s\n", s.QuotaError)
	default:
		fmt.Fprintln(w, "  unavailable")
	}

	fmt.Fprintln(w, "\nLocal usage")
	headers := []string{"Period", "Input", "Cached", "Output", "Total", "Cost", "Sessions"}
	right := []bool{false, true, true, true, true, true, true}
	rows := make([][]string, 0, len(s.Periods))
	hasUnpriced := false
	for _, p := range s.Periods {
		unpriced := p.UnpricedTokens > 0
		hasUnpriced = hasUnpriced || unpriced
		rows = append(rows, []string{
			p.Name,
			formatInt(p.InputTokens),
			formatInt(p.CachedInputTokens),
			formatInt(p.OutputTokens),
			formatInt(p.TotalTokens),
			formatCost(p.CostUSD, unpriced),
			fmt.Sprintf("%d", p.Sessions),
		})
	}
	renderTable(w, headers, right, rows)
	if hasUnpriced {
		fmt.Fprintln(w, "* includes tokens with no matching price")
	}
	fmt.Fprintf(w, "\nPricing: %s", s.PricingOrigin)
	if s.PricingSource != "" {
		fmt.Fprintf(w, " (%s)", s.PricingSource)
	}
	fmt.Fprintln(w)
}

type DailyOutput struct {
	Timezone      string      `json:"timezone"`
	Since         string      `json:"since,omitempty"`
	Until         string      `json:"until,omitempty"`
	PricingOrigin string      `json:"pricing_origin"`
	PricingSource string      `json:"pricing_source,omitempty"`
	Currency      string      `json:"currency"`
	Rows          []DailyRow  `json:"rows"`
	Total         TokenTotals `json:"total"`
}

func renderDaily(w io.Writer, d *DailyOutput) {
	if len(d.Rows) == 0 {
		fmt.Fprintln(w, "No usage found.")
		return
	}
	headers := []string{"Date", "Input", "Cached", "Output", "Total", "Cost", "Sessions"}
	right := []bool{false, true, true, true, true, true, true}
	rows := make([][]string, 0, len(d.Rows)+1)
	for _, r := range d.Rows {
		rows = append(rows, []string{
			r.Date,
			formatInt(r.InputTokens),
			formatInt(r.CachedInputTokens),
			formatInt(r.OutputTokens),
			formatInt(r.TotalTokens),
			formatCost(r.CostUSD, r.UnpricedTokens > 0),
			fmt.Sprintf("%d", r.Sessions),
		})
	}
	t := d.Total
	rows = append(rows, []string{
		"Total",
		formatInt(t.InputTokens),
		formatInt(t.CachedInputTokens),
		formatInt(t.OutputTokens),
		formatInt(t.TotalTokens),
		formatCost(t.CostUSD, t.UnpricedTokens > 0),
		fmt.Sprintf("%d", t.Sessions),
	})
	renderTable(w, headers, right, rows)
	if hasUnpricedTotal(d.Total) {
		fmt.Fprintln(w, "* includes tokens with no matching price")
	}
}

func hasUnpricedTotal(t TokenTotals) bool { return t.UnpricedTokens > 0 }

type MonthlyOutput struct {
	Timezone      string       `json:"timezone"`
	Since         string       `json:"since,omitempty"`
	Until         string       `json:"until,omitempty"`
	PricingOrigin string       `json:"pricing_origin"`
	PricingSource string       `json:"pricing_source,omitempty"`
	Currency      string       `json:"currency"`
	Rows          []MonthlyRow `json:"rows"`
	Total         TokenTotals  `json:"total"`
}

func renderMonthly(w io.Writer, d *MonthlyOutput) {
	if len(d.Rows) == 0 {
		fmt.Fprintln(w, "No usage found.")
		return
	}
	headers := []string{"Month", "Input", "Cached", "Output", "Total", "Cost", "Sessions"}
	right := []bool{false, true, true, true, true, true, true}
	rows := make([][]string, 0, len(d.Rows)+1)
	for _, r := range d.Rows {
		rows = append(rows, []string{
			r.Month,
			formatInt(r.InputTokens),
			formatInt(r.CachedInputTokens),
			formatInt(r.OutputTokens),
			formatInt(r.TotalTokens),
			formatCost(r.CostUSD, r.UnpricedTokens > 0),
			fmt.Sprintf("%d", r.Sessions),
		})
	}
	t := d.Total
	rows = append(rows, []string{
		"Total",
		formatInt(t.InputTokens),
		formatInt(t.CachedInputTokens),
		formatInt(t.OutputTokens),
		formatInt(t.TotalTokens),
		formatCost(t.CostUSD, t.UnpricedTokens > 0),
		fmt.Sprintf("%d", t.Sessions),
	})
	renderTable(w, headers, right, rows)
	if hasUnpricedTotal(d.Total) {
		fmt.Fprintln(w, "* includes tokens with no matching price")
	}
}

type SessionOutput struct {
	Timezone      string       `json:"timezone"`
	PricingOrigin string       `json:"pricing_origin"`
	PricingSource string       `json:"pricing_source,omitempty"`
	Currency      string       `json:"currency"`
	Rows          []SessionRow `json:"rows"`
}

func renderSessions(w io.Writer, s *SessionOutput, loc *time.Location) {
	if len(s.Rows) == 0 {
		fmt.Fprintln(w, "No sessions found.")
		return
	}
	headers := []string{"Last used", "Project", "Model", "Input", "Cached", "Output", "Cost", "Session"}
	right := []bool{false, false, false, true, true, true, true, false}
	rows := make([][]string, 0, len(s.Rows))
	for _, r := range s.Rows {
		label := r.ID
		if r.Name != "" {
			label = r.Name
		} else if r.Title != "" {
			label = r.Title
		}
		rows = append(rows, []string{
			r.LastUsed.In(loc).Format("2006-01-02"),
			truncateRunes(projectBase(r.Project), 18),
			truncateRunes(r.Model, 14),
			formatInt(r.InputTokens),
			formatInt(r.CachedInputTokens),
			formatInt(r.OutputTokens),
			formatCost(r.CostUSD, r.UnpricedTokens > 0),
			truncateRunes(label, 40),
		})
	}
	renderTable(w, headers, right, rows)
}

type PricingOutput struct {
	Origin string        `json:"origin"`
	Config PricingConfig `json:"config"`
}

func renderPricing(w io.Writer, p *PricingTable) {
	fmt.Fprintf(w, "Pricing origin: %s\n", p.Origin)
	if p.Config.Source != "" {
		fmt.Fprintf(w, "Configured source: %s\n", p.Config.Source)
	}
	fmt.Fprintf(w, "Currency: %s\n\n", p.Config.Currency)
	for i := range p.Config.Models {
		m := &p.Config.Models[i]
		fmt.Fprintf(w, "%s", m.ID)
		if len(m.Aliases) > 0 {
			fmt.Fprintf(w, " (aliases: %s)", strings.Join(m.Aliases, ", "))
		}
		fmt.Fprintln(w)
		if m.EffectiveFrom != "" {
			fmt.Fprintf(w, "  effective: %s\n", m.EffectiveFrom)
		}
		var previousMax *uint64
		for _, tier := range m.Tiers {
			context := "any"
			if tier.MaxInputTokens != nil {
				context = "<=" + formatInt(*tier.MaxInputTokens)
			} else if previousMax != nil {
				context = ">" + formatInt(*previousMax)
			}
			fmt.Fprintf(w, "  %-12s input $%.2f  cached $%.2f  output $%.2f (per 1M tokens)\n",
				context, tier.InputPerMTok, tier.CachedInputPerMTok, tier.OutputPerMTok)
			previousMax = tier.MaxInputTokens
		}
		fmt.Fprintln(w)
	}
}

type DoctorOutput struct {
	Version            string   `json:"version"`
	SakanaHome         string   `json:"sakana_home"`
	SessionsDB         string   `json:"sessions_db"`
	SessionsDBExists   bool     `json:"sessions_db_exists"`
	SQLite3Path        string   `json:"sqlite3_path,omitempty"`
	Sessions           int      `json:"sessions"`
	TranscriptsFound   int      `json:"transcripts_found"`
	TranscriptsMissing int      `json:"transcripts_missing"`
	UsageRecords       int      `json:"usage_records"`
	Warnings           []string `json:"warnings,omitempty"`
	PricingOrigin      string   `json:"pricing_origin"`
	BaseURL            string   `json:"base_url"`
	Timezone           string   `json:"timezone"`
	APIKey             string   `json:"api_key"`
}

func renderDoctor(w io.Writer, d *DoctorOutput) {
	fmt.Fprintf(w, "sakana-usage %s\n", d.Version)
	fmt.Fprintf(w, "sakana home: %s\n", d.SakanaHome)
	fmt.Fprintf(w, "sessions.db: %s (%s)\n", d.SessionsDB, map[bool]string{true: "found", false: "not found"}[d.SessionsDBExists])
	if d.SQLite3Path != "" {
		fmt.Fprintf(w, "sqlite3: %s\n", d.SQLite3Path)
	} else {
		fmt.Fprintln(w, "sqlite3: not found in PATH")
	}
	fmt.Fprintf(w, "sessions: %d (transcripts: %d found, %d missing)\n", d.Sessions, d.TranscriptsFound, d.TranscriptsMissing)
	fmt.Fprintf(w, "usage events: %d\n", d.UsageRecords)
	fmt.Fprintf(w, "pricing: %s\n", d.PricingOrigin)
	fmt.Fprintf(w, "timezone: %s\n", d.Timezone)
	fmt.Fprintf(w, "base url: %s\n", d.BaseURL)
	fmt.Fprintf(w, "api key: %s\n", d.APIKey)
	for _, warning := range d.Warnings {
		fmt.Fprintf(w, "warning: %s\n", warning)
	}
}
