package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// TimedLimit is one subscription usage window from /v1/usage.
type TimedLimit struct {
	UsagePercent float64    `json:"usage_percent"`
	ResetAt      *time.Time `json:"reset_at,omitempty"`
}

// PaygUsage is the optional pay-as-you-go balance from /v1/usage.
type PaygUsage struct {
	AvailableAmountMicroUSD int64 `json:"available_amount_micro_usd"`
}

// Quota mirrors the response shape used by Sakana Code's /usage panel.
type Quota struct {
	BillingMode string      `json:"billing_mode"`
	WindowUsage *TimedLimit `json:"window_usage,omitempty"`
	WeeklyUsage *TimedLimit `json:"weekly_usage,omitempty"`
	PayAsYouGo  *PaygUsage  `json:"pay_as_you_go,omitempty"`
}

type QuotaOutput struct {
	FetchedAt    time.Time `json:"fetched_at"`
	Quota        *Quota    `json:"quota"`
	APIKeySource string    `json:"api_key_source,omitempty"`
}

func queryQuota(cfg *appConfig, allowKeychain bool) (*Quota, string, error) {
	key, source, err := resolveAPIKey(cfg.sakanaHome, allowKeychain)
	if err != nil {
		return nil, "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	q, err := fetchQuota(ctx, cfg.baseURL, key)
	if err != nil {
		return nil, source, err
	}
	return q, source, nil
}

func fetchQuota(ctx context.Context, baseURL, apiKey string) (*Quota, error) {
	url := strings.TrimRight(baseURL, "/") + "/usage"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("create quota request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "sakana-usage/"+version)

	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("quota API: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read quota response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		text := strings.TrimSpace(string(body))
		if text == "" {
			text = resp.Status
		}
		return nil, fmt.Errorf("quota API: %s: %s", resp.Status, text)
	}

	var q Quota
	if err := json.Unmarshal(body, &q); err != nil {
		return nil, fmt.Errorf("decode quota response: %w", err)
	}
	return &q, nil
}

// resolveAPIKey checks, in order:
//  1. SAKANA_API_KEY
//  2. <sakana home>/credentials.json (the file store used by unsigned builds)
//  3. macOS Keychain entry used by signed Sakana Code builds
func resolveAPIKey(sakanaHome string, allowKeychain bool) (string, string, error) {
	if key := strings.TrimSpace(os.Getenv("SAKANA_API_KEY")); key != "" {
		return key, "env SAKANA_API_KEY", nil
	}

	credPath := filepath.Join(sakanaHome, "credentials.json")
	if data, err := os.ReadFile(credPath); err == nil {
		var vault struct {
			Credentials map[string]string `json:"credentials"`
		}
		if json.Unmarshal(data, &vault) == nil {
			if key := strings.TrimSpace(vault.Credentials["system/api_key"]); key != "" {
				return key, credPath, nil
			}
		}
	}

	if allowKeychain && runtime.GOOS == "darwin" {
		if bin, err := exec.LookPath("security"); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, bin,
				"find-generic-password",
				"-s", "sakanacode",
				"-a", "cred:system/api_key",
				"-w",
			)
			if out, err := cmd.Output(); err == nil {
				if key := strings.TrimSpace(string(out)); key != "" {
					return key, "macOS Keychain (sakanacode)", nil
				}
			}
		}
	}

	return "", "", errors.New("API key not found: set SAKANA_API_KEY or sign in with `sakana login`")
}
