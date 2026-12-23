package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFetchQuota(t *testing.T) {
	var gotAuth, gotPath string
	ts := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"billing_mode": "subscription",
			"window_usage": {"usage_percent": 25.5, "reset_at": "` + ts.Format(time.RFC3339) + `"},
			"weekly_usage": {"usage_percent": 10},
			"pay_as_you_go": {"available_amount_micro_usd": -10000}
		}`))
	}))
	defer server.Close()

	q, err := fetchQuota(context.Background(), server.URL+"/", "secret-key")
	if err != nil {
		t.Fatalf("fetchQuota: %v", err)
	}
	if gotAuth != "Bearer secret-key" {
		t.Errorf("Authorization=%q", gotAuth)
	}
	if gotPath != "/usage" {
		t.Errorf("path=%q, want /usage", gotPath)
	}
	if q.BillingMode != "subscription" || q.WindowUsage == nil || q.WindowUsage.UsagePercent != 25.5 {
		t.Fatalf("quota=%+v", q)
	}
	if q.WindowUsage.ResetAt == nil || !q.WindowUsage.ResetAt.Equal(ts) {
		t.Fatalf("reset_at=%v, want %v", q.WindowUsage.ResetAt, ts)
	}
	if q.WeeklyUsage == nil || q.WeeklyUsage.ResetAt != nil {
		t.Fatalf("weekly=%+v", q.WeeklyUsage)
	}
	if q.PayAsYouGo == nil || q.PayAsYouGo.AvailableAmountMicroUSD != -10000 {
		t.Fatalf("payg=%+v", q.PayAsYouGo)
	}
}

func TestFetchQuotaErrorStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusUnauthorized)
	}))
	defer server.Close()
	if _, err := fetchQuota(context.Background(), server.URL, "key"); err == nil {
		t.Fatal("expected an error for 401")
	}
}

func TestResolveAPIKeyEnvAndFile(t *testing.T) {
	t.Setenv("SAKANA_API_KEY", "env-key")
	key, source, err := resolveAPIKey(t.TempDir(), false)
	if err != nil || key != "env-key" || source != "env SAKANA_API_KEY" {
		t.Fatalf("env: key=%q source=%q err=%v", key, source, err)
	}

	t.Setenv("SAKANA_API_KEY", "")
	home := t.TempDir()
	cred := filepath.Join(home, "credentials.json")
	if err := os.WriteFile(cred, []byte(`{"version":1,"credentials":{"system/api_key":"file-key"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	key, source, err = resolveAPIKey(home, false)
	if err != nil || key != "file-key" || source != cred {
		t.Fatalf("file: key=%q source=%q err=%v", key, source, err)
	}
}
