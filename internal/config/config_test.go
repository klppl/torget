package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "salla.toml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDefaultsWithoutFile(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "missing.toml"), false)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != ":8080" || len(cfg.Sources) != 7 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	sc := cfg.SourceConfigs()
	for _, s := range sc {
		if s.Interval != 12*time.Minute {
			t.Errorf("%s interval %s", s.Name, s.Interval)
		}
		if s.Name == "digg" && s.Enabled {
			t.Error("digg should be off by default")
		}
	}
	if cfg.Sources[0].Label != "Hacker News" || cfg.Sources[0].Short != "HN" {
		t.Errorf("labels: %+v", cfg.Sources[0])
	}
}

func TestMissingExplicitFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "missing.toml"), true); err == nil {
		t.Fatal("want error for missing explicit file")
	}
}

func TestExampleFileLoads(t *testing.T) {
	cfg, err := Load("../../salla.example.toml", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Sources) != 7 || cfg.Sources[3].Interval != 15*time.Minute {
		t.Fatalf("example: %+v", cfg.Sources)
	}
}

func TestOverridesAndErrors(t *testing.T) {
	cfg, err := Load(write(t, `
listen = ":9000"
fuzzy = true
[[source]]
kind = "hn"
interval = "5m"
`), true)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != ":9000" || !cfg.Fuzzy || len(cfg.Sources) != 1 || cfg.Sources[0].Name != "hn" || cfg.Sources[0].Interval != 5*time.Minute {
		t.Fatalf("got %+v", cfg)
	}
	if cfg.RetentionDays != 14 {
		t.Errorf("defaults lost: retention %d", cfg.RetentionDays)
	}

	for name, body := range map[string]string{
		"unknown key": "lisen = \":1\"\n",
		"no kind":     "[[source]]\nname = \"x\"\n",
		"duplicate":   "[[source]]\nkind = \"hn\"\n[[source]]\nkind = \"hn\"\n",
		"interval":    "[[source]]\nkind = \"hn\"\ninterval = \"10s\"\n",
	} {
		if _, err := Load(write(t, body), true); err == nil {
			t.Errorf("%s: want error", name)
		} else if testing.Verbose() {
			t.Logf("%s: %v", name, strings.TrimSpace(err.Error()))
		}
	}
}
