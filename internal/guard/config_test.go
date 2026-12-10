package guard

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "guard.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadConfig(t *testing.T) {
	cfg, err := LoadConfig(writeConfig(t, "budget_usd: 1\nprices:\n  send_sms: 0.3\nallow_destructive: [delete_branch]\ndedupe_window: 2m\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BudgetUSD != 1 || cfg.Prices["send_sms"] != 0.3 || cfg.AllowDestructive[0] != "delete_branch" || cfg.DedupeWindow != 2*time.Minute {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func TestLoadConfigRefusesMistakes(t *testing.T) {
	for body, want := range map[string]string{
		"prices:\n  send_sms: 0.3\n":               "budget_usd",
		"budget_usd: 1\nprices:\n  send_sms: -1\n": "send_sms",
		"budget_usd: -2\n":                         "budget_usd",
		"dedupe_window: soon\n":                    "dedupe_window",
		"budget_usd: 1\nprice:\n  send_sms: 0.3\n": "price",
	} {
		if _, err := LoadConfig(writeConfig(t, body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want one naming %s", body, err, want)
		}
	}
}

func TestAnEmptyConfigMeansNoLimits(t *testing.T) {
	cfg, err := LoadConfig(writeConfig(t, ""))
	if err != nil || cfg.BudgetUSD != 0 || len(cfg.Prices) != 0 {
		t.Fatalf("cfg = %+v, %v", cfg, err)
	}
}
