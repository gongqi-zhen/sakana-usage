package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func cmdSummary(cfg *appConfig, args []string, out, errOut io.Writer) error {
	if err := parseNoFlags("summary", args, errOut); err != nil {
		return err
	}
	loc, err := loadLocation(cfg.tz)
	if err != nil {
		return err
	}
	pricing, err := loadPricing(cfg.pricingPath)
	if err != nil {
		return err
	}
	_, records, warnings, err := loadLocalUsage(cfg.sakanaHome, pricing)
	if err != nil {
		return err
	}
	printWarnings(errOut, warnings)

	now := time.Now()
	res := &SummaryOutput{
		GeneratedAt:   now.In(loc).Format(time.RFC3339),
		Timezone:      timezoneName(loc),
		PricingOrigin: pricing.Origin,
		PricingSource: pricing.Config.Source,
		Currency:      pricing.Config.Currency,
		Periods:       buildSummaryPeriods(records, now, loc),
	}
	if cfg.noQuota {
		res.QuotaSkipped = true
	} else {
		q, _, qerr := queryQuota(cfg, !cfg.noKeychain)
		if qerr != nil {
			res.QuotaError = qerr.Error()
		} else {
			res.Quota = q
		}
	}

	if cfg.jsonOut {
		return writeJSON(out, res)
	}
	renderSummary(out, res, loc, now)
	return nil
}

func cmdDaily(cfg *appConfig, args []string, out, errOut io.Writer) error {
	fs := flag.NewFlagSet("daily", flag.ContinueOnError)
	fs.SetOutput(errOut)
	since := fs.String("since", "", "start date (YYYY-MM-DD, inclusive)")
	until := fs.String("until", "", "end date (YYYY-MM-DD, inclusive)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("daily: unexpected argument %q", fs.Arg(0))
	}

	loc, err := loadLocation(cfg.tz)
	if err != nil {
		return err
	}
	filter, err := parseDateRange(*since, *until, loc)
	if err != nil {
		return err
	}
	pricing, err := loadPricing(cfg.pricingPath)
	if err != nil {
		return err
	}
	_, records, warnings, err := loadLocalUsage(cfg.sakanaHome, pricing)
	if err != nil {
		return err
	}
	printWarnings(errOut, warnings)

	res := &DailyOutput{
		Timezone:      timezoneName(loc),
		Since:         *since,
		Until:         *until,
		PricingOrigin: pricing.Origin,
		PricingSource: pricing.Config.Source,
		Currency:      pricing.Config.Currency,
		Rows:          dailyRows(records, loc, filter),
		Total:         totalsFor(records, filter),
	}
	if cfg.jsonOut {
		return writeJSON(out, res)
	}
	renderDaily(out, res)
	return nil
}

func cmdMonthly(cfg *appConfig, args []string, out, errOut io.Writer) error {
	fs := flag.NewFlagSet("monthly", flag.ContinueOnError)
	fs.SetOutput(errOut)
	since := fs.String("since", "", "start date (YYYY-MM-DD, inclusive)")
	until := fs.String("until", "", "end date (YYYY-MM-DD, inclusive)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("monthly: unexpected argument %q", fs.Arg(0))
	}

	loc, err := loadLocation(cfg.tz)
	if err != nil {
		return err
	}
	filter, err := parseDateRange(*since, *until, loc)
	if err != nil {
		return err
	}
	pricing, err := loadPricing(cfg.pricingPath)
	if err != nil {
		return err
	}
	_, records, warnings, err := loadLocalUsage(cfg.sakanaHome, pricing)
	if err != nil {
		return err
	}
	printWarnings(errOut, warnings)

	res := &MonthlyOutput{
		Timezone:      timezoneName(loc),
		Since:         *since,
		Until:         *until,
		PricingOrigin: pricing.Origin,
		PricingSource: pricing.Config.Source,
		Currency:      pricing.Config.Currency,
		Rows:          monthlyRows(records, loc, filter),
		Total:         totalsFor(records, filter),
	}
	if cfg.jsonOut {
		return writeJSON(out, res)
	}
	renderMonthly(out, res)
	return nil
}

func cmdSession(cfg *appConfig, args []string, out, errOut io.Writer) error {
	fs := flag.NewFlagSet("session", flag.ContinueOnError)
	fs.SetOutput(errOut)
	since := fs.String("since", "", "start date (YYYY-MM-DD, inclusive)")
	until := fs.String("until", "", "end date (YYYY-MM-DD, inclusive)")
	limit := fs.Int("limit", 20, "maximum sessions to show (0 = all)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("session: unexpected argument %q", fs.Arg(0))
	}
	if *limit < 0 {
		return fmt.Errorf("session: --limit must be >= 0")
	}

	loc, err := loadLocation(cfg.tz)
	if err != nil {
		return err
	}
	filter, err := parseDateRange(*since, *until, loc)
	if err != nil {
		return err
	}
	pricing, err := loadPricing(cfg.pricingPath)
	if err != nil {
		return err
	}
	metas, records, warnings, err := loadLocalUsage(cfg.sakanaHome, pricing)
	if err != nil {
		return err
	}
	printWarnings(errOut, warnings)

	res := &SessionOutput{
		Timezone:      timezoneName(loc),
		PricingOrigin: pricing.Origin,
		PricingSource: pricing.Config.Source,
		Currency:      pricing.Config.Currency,
		Rows:          sessionRows(metas, records, filter, *limit),
	}
	if cfg.jsonOut {
		return writeJSON(out, res)
	}
	renderSessions(out, res, loc)
	return nil
}

func cmdQuota(cfg *appConfig, args []string, out, errOut io.Writer) error {
	if err := parseNoFlags("quota", args, errOut); err != nil {
		return err
	}
	loc, err := loadLocation(cfg.tz)
	if err != nil {
		return err
	}
	q, source, err := queryQuota(cfg, !cfg.noKeychain)
	if err != nil {
		return err
	}
	now := time.Now()
	if cfg.jsonOut {
		return writeJSON(out, QuotaOutput{FetchedAt: now.In(loc), Quota: q, APIKeySource: source})
	}
	renderQuota(out, "", q, loc, now)
	return nil
}

func cmdPricing(cfg *appConfig, args []string, out, errOut io.Writer) error {
	if err := parseNoFlags("pricing", args, errOut); err != nil {
		return err
	}
	pricing, err := loadPricing(cfg.pricingPath)
	if err != nil {
		return err
	}
	if cfg.jsonOut {
		return writeJSON(out, PricingOutput{Origin: pricing.Origin, Config: pricing.Config})
	}
	renderPricing(out, pricing)
	return nil
}

func cmdDoctor(cfg *appConfig, args []string, out, errOut io.Writer) error {
	if err := parseNoFlags("doctor", args, errOut); err != nil {
		return err
	}
	loc, err := loadLocation(cfg.tz)
	if err != nil {
		return err
	}
	pricing, err := loadPricing(cfg.pricingPath)
	if err != nil {
		return err
	}

	dbPath := filepath.Join(cfg.sakanaHome, "sessions.db")
	_, dbErr := os.Stat(dbPath)
	dbExists := dbErr == nil
	sqlite3Path, _ := exec.LookPath("sqlite3")

	metas, records, warnings, loadErr := loadLocalUsage(cfg.sakanaHome, pricing)
	if loadErr != nil {
		warnings = append(warnings, loadErr.Error())
	}
	found, missing := 0, 0
	for _, m := range metas {
		if m.TranscriptPath == "" {
			missing++
			continue
		}
		if _, err := os.Stat(m.TranscriptPath); err == nil {
			found++
		} else {
			missing++
		}
	}

	apiKeyStatus := "not found (env SAKANA_API_KEY or credentials.json)"
	if !cfg.noKeychain {
		apiKeyStatus = "not found (env SAKANA_API_KEY, credentials.json, or macOS Keychain)"
	}
	if _, source, keyErr := resolveAPIKey(cfg.sakanaHome, !cfg.noKeychain); keyErr == nil {
		apiKeyStatus = "found (" + source + ")"
	}

	res := &DoctorOutput{
		Version:            version,
		SakanaHome:         cfg.sakanaHome,
		SessionsDB:         dbPath,
		SessionsDBExists:   dbExists,
		SQLite3Path:        sqlite3Path,
		Sessions:           len(metas),
		TranscriptsFound:   found,
		TranscriptsMissing: missing,
		UsageRecords:       len(records),
		Warnings:           warnings,
		PricingOrigin:      pricing.Origin,
		BaseURL:            cfg.baseURL,
		Timezone:           timezoneName(loc),
		APIKey:             apiKeyStatus,
	}
	if cfg.jsonOut {
		return writeJSON(out, res)
	}
	renderDoctor(out, res)
	return nil
}
