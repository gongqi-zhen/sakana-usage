package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// SessionMeta mirrors the sessions table in ~/.sakana/sessions.db.
type SessionMeta struct {
	ID              string
	Project         string
	UIKind          string
	Title           string
	Name            string
	Model           string
	ReasoningEffort string
	Turns           int
	CreatedAt       time.Time
	UpdatedAt       time.Time
	TranscriptPath  string
}

// UsageRecord is one derived usage delta from a token_usage event.
type UsageRecord struct {
	SessionID         string
	Project           string
	Model             string
	Timestamp         time.Time
	InputTokens       uint64
	CachedInputTokens uint64
	OutputTokens      uint64
	ContextTokens     uint64
	CostUSD           float64
	Priced            bool
}

type rawTokenUsage struct {
	Type                   string `json:"type"`
	TS                     int64  `json:"ts"`
	ContextTokens          uint64 `json:"context_tokens"`
	LastOutputTokens       uint64 `json:"last_output_tokens"`
	TotalInputTokens       uint64 `json:"total_input_tokens"`
	TotalOutputTokens      uint64 `json:"total_output_tokens"`
	TotalCachedInputTokens uint64 `json:"total_cached_input_tokens"`
}

// loadLocalUsage reads sessions.db metadata and the per-project transcripts.
// The database is only read; the transcripts are the source of truth for
// per-turn token deltas.
func loadLocalUsage(sakanaHome string, pricing *PricingTable) ([]SessionMeta, []UsageRecord, []string, error) {
	dbPath := filepath.Join(sakanaHome, "sessions.db")
	if _, err := os.Stat(dbPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, []string{fmt.Sprintf("sessions.db not found: %s", dbPath)}, nil
		}
		return nil, nil, nil, fmt.Errorf("stat %s: %w", dbPath, err)
	}

	metas, err := loadSessionMetas(dbPath)
	if err != nil {
		return nil, nil, nil, err
	}

	var records []UsageRecord
	var warnings []string
	for i := range metas {
		meta := &metas[i]
		if meta.ID == "" || meta.Project == "" {
			continue
		}
		meta.TranscriptPath = filepath.Join(meta.Project, ".sakana", "sessions", meta.ID+".jsonl")
		if _, err := os.Stat(meta.TranscriptPath); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				warnings = append(warnings, fmt.Sprintf("stat %s: %v", meta.TranscriptPath, err))
			}
			continue
		}
		rs, ws, err := parseTranscript(meta.TranscriptPath, *meta, pricing)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("parse %s: %v", meta.TranscriptPath, err))
			continue
		}
		warnings = append(warnings, ws...)
		records = append(records, rs...)
	}
	return metas, records, warnings, nil
}

func loadSessionMetas(dbPath string) ([]SessionMeta, error) {
	if _, err := exec.LookPath("sqlite3"); err != nil {
		return nil, fmt.Errorf("sqlite3 CLI not found in PATH (needed to read %s)", dbPath)
	}

	const query = `SELECT id, project,
		COALESCE(ui_kind,'') AS ui_kind,
		COALESCE(title,'') AS title,
		COALESCE(name,'') AS name,
		COALESCE(model,'') AS model,
		COALESCE(reasoning_effort,'') AS reasoning_effort,
		COALESCE(turns,0) AS turns,
		created_at,
		updated_at
		FROM sessions ORDER BY updated_at DESC`
	cmd := exec.Command("sqlite3", "-readonly", "-json", dbPath, query)
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && len(exitErr.Stderr) > 0 {
			return nil, fmt.Errorf("read sessions.db: %s", bytes.TrimSpace(exitErr.Stderr))
		}
		return nil, fmt.Errorf("read sessions.db: %w", err)
	}

	trimmed := bytes.TrimSpace(out)
	if len(trimmed) == 0 {
		return nil, nil
	}

	var raw []struct {
		ID              string `json:"id"`
		Project         string `json:"project"`
		UIKind          string `json:"ui_kind"`
		Title           string `json:"title"`
		Name            string `json:"name"`
		Model           string `json:"model"`
		ReasoningEffort string `json:"reasoning_effort"`
		Turns           int    `json:"turns"`
		CreatedAt       int64  `json:"created_at"`
		UpdatedAt       int64  `json:"updated_at"`
	}
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return nil, fmt.Errorf("parse sessions.db output: %w", err)
	}

	metas := make([]SessionMeta, 0, len(raw))
	for _, r := range raw {
		metas = append(metas, SessionMeta{
			ID:              r.ID,
			Project:         r.Project,
			UIKind:          r.UIKind,
			Title:           r.Title,
			Name:            r.Name,
			Model:           r.Model,
			ReasoningEffort: r.ReasoningEffort,
			Turns:           r.Turns,
			CreatedAt:       time.UnixMilli(r.CreatedAt),
			UpdatedAt:       time.UnixMilli(r.UpdatedAt),
		})
	}
	return metas, nil
}

// parseTranscript turns cumulative totals in token_usage events into per-turn
// deltas. Sakana Code resets its cumulative counters when a session is resumed
// in a new process, so a decrease is treated as the start of a new segment.
func parseTranscript(path string, meta SessionMeta, pricing *PricingTable) ([]UsageRecord, []string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()

	r := bufio.NewReaderSize(f, 64*1024)
	var records []UsageRecord
	var warnings []string
	var prevInput, prevOutput, prevCached uint64
	lineNo := 0

	for {
		line, readErr := r.ReadBytes('\n')
		if len(line) > 0 {
			lineNo++
			if bytes.Contains(line, []byte("token_usage")) {
				var raw rawTokenUsage
				if err := json.Unmarshal(bytes.TrimSpace(line), &raw); err != nil {
					warnings = append(warnings, fmt.Sprintf("%s:%d: bad JSON: %v", path, lineNo, err))
				} else if raw.Type == "token_usage" {
					reset := raw.TotalInputTokens < prevInput ||
						raw.TotalOutputTokens < prevOutput ||
						raw.TotalCachedInputTokens < prevCached

					var dInput, dOutput, dCached uint64
					if reset {
						dInput = raw.TotalInputTokens
						dOutput = raw.TotalOutputTokens
						dCached = raw.TotalCachedInputTokens
					} else {
						dInput = raw.TotalInputTokens - prevInput
						dOutput = raw.TotalOutputTokens - prevOutput
						dCached = raw.TotalCachedInputTokens - prevCached
					}
					prevInput = raw.TotalInputTokens
					prevOutput = raw.TotalOutputTokens
					prevCached = raw.TotalCachedInputTokens

					if dInput == 0 && dOutput == 0 && dCached == 0 {
						continue
					}
					if dCached > dInput {
						dCached = dInput
					}
					ts := time.UnixMilli(raw.TS)
					cost, priced := pricing.Cost(meta.Model, ts, dInput, dCached, dOutput, raw.ContextTokens)
					records = append(records, UsageRecord{
						SessionID:         meta.ID,
						Project:           meta.Project,
						Model:             meta.Model,
						Timestamp:         ts,
						InputTokens:       dInput,
						CachedInputTokens: dCached,
						OutputTokens:      dOutput,
						ContextTokens:     raw.ContextTokens,
						CostUSD:           cost,
						Priced:            priced,
					})
				}
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return records, warnings, readErr
		}
	}
	return records, warnings, nil
}
