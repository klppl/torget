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
	p := filepath.Join(t.TempDir(), "torget.toml")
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
	if cfg.Listen != ":8080" || len(cfg.Sources) != 6 || !cfg.Fuzzy || cfg.DB != "torget.db" || cfg.BaseURL != "" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	sc := cfg.SourceConfigs()
	for _, s := range sc {
		if s.Interval != 12*time.Minute {
			t.Errorf("%s interval %s", s.Name, s.Interval)
		}
		if !s.Enabled {
			t.Errorf("%s should be on by default", s.Name)
		}
	}
	if cfg.Sources[0].Label != "Hacker News" || cfg.Sources[0].Short != "HN" {
		t.Errorf("labels: %+v", cfg.Sources[0])
	}
	for _, s := range cfg.Sources {
		want := 1.0
		if s.Name == "feber" {
			want = 0.5
		}
		if s.Weight != want {
			t.Errorf("%s weight %v, want %v", s.Name, s.Weight, want)
		}
	}
}

func TestMissingExplicitFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "missing.toml"), true); err == nil {
		t.Fatal("want error for missing explicit file")
	}
}

func TestExampleFileLoads(t *testing.T) {
	cfg, err := Load("../../torget.example.toml", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Sources) != 6 || cfg.Sources[3].Interval != 15*time.Minute || cfg.Sources[5].Weight != 0.5 || !cfg.Fuzzy {
		t.Fatalf("example: %+v", cfg)
	}
	def := Default()
	if cfg.DB != def.DB || cfg.UserAgent != def.UserAgent || cfg.Listen != def.Listen {
		t.Errorf("example disagrees with defaults: %+v", cfg)
	}
}

func TestOverridesAndErrors(t *testing.T) {
	cfg, err := Load(write(t, `
listen = ":9000"
fuzzy = false
base_url = "https://torget.example/"
[[source]]
kind = "hn"
interval = "5m"
weight = 2.5
`), true)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BaseURL != "https://torget.example" || cfg.Sources[0].Weight != 2.5 {
		t.Errorf("base_url/weight: %q %v", cfg.BaseURL, cfg.Sources[0].Weight)
	}
	if cfg.Listen != ":9000" || cfg.Fuzzy || len(cfg.Sources) != 1 || cfg.Sources[0].Name != "hn" || cfg.Sources[0].Interval != 5*time.Minute {
		t.Fatalf("got %+v", cfg)
	}
	if cfg.RetentionDays != 14 {
		t.Errorf("defaults lost: retention %d", cfg.RetentionDays)
	}

	for name, body := range map[string]string{
		"unknown key":  "lisen = \":1\"\n",
		"no kind":      "[[source]]\nname = \"x\"\n",
		"duplicate":    "[[source]]\nkind = \"hn\"\n[[source]]\nkind = \"hn\"\n",
		"interval":     "[[source]]\nkind = \"hn\"\ninterval = \"10s\"\n",
		"weight neg":   "[[source]]\nkind = \"hn\"\nweight = -1.0\n",
		"weight big":   "[[source]]\nkind = \"hn\"\nweight = 10.5\n",
		"weight nan":   "[[source]]\nkind = \"hn\"\nweight = nan\n",
		"base_url rel": "base_url = \"/torget\"\n",
		"base_url ftp": "base_url = \"ftp://x.example\"\n",
		"base_url bad": "base_url = \"https://\"\n",
	} {
		if _, err := Load(write(t, body), true); err == nil {
			t.Errorf("%s: want error", name)
		} else if testing.Verbose() {
			t.Logf("%s: %v", name, strings.TrimSpace(err.Error()))
		}
	}
}

func TestWeightBoundary(t *testing.T) {
	cfg, err := Load(write(t, "[[source]]\nkind = \"hn\"\nweight = 10.0\n"), true)
	if err != nil || cfg.Sources[0].Weight != 10 {
		t.Fatalf("weight 10: %v %+v", err, cfg.Sources)
	}
}

func TestLegacyFallback(t *testing.T) {
	t.Chdir(t.TempDir())
	if p, legacy := ResolvePath(DefaultPath, false); p != DefaultPath || legacy {
		t.Errorf("no files: %q %v", p, legacy)
	}
	touch(t, LegacyPath)
	touch(t, LegacyDB)
	if p, legacy := ResolvePath(DefaultPath, false); p != LegacyPath || !legacy {
		t.Errorf("legacy config: %q %v", p, legacy)
	}
	if p, legacy := ResolvePath(DefaultPath, true); p != DefaultPath || legacy {
		t.Errorf("explicit -config must not fall back: %q %v", p, legacy)
	}
	cfg := Default()
	if !cfg.ResolveDB() || cfg.DB != LegacyDB {
		t.Errorf("legacy db: %q", cfg.DB)
	}
	cfg = Default()
	cfg.DB = "other.db"
	if cfg.ResolveDB() || cfg.DB != "other.db" {
		t.Errorf("custom db must stay: %q", cfg.DB)
	}

	touch(t, DefaultPath)
	touch(t, DefaultDB)
	if p, legacy := ResolvePath(DefaultPath, false); p != DefaultPath || legacy {
		t.Errorf("new config present: %q %v", p, legacy)
	}
	cfg = Default()
	if cfg.ResolveDB() || cfg.DB != DefaultDB {
		t.Errorf("new db present: %q", cfg.DB)
	}
}

func touch(t *testing.T, p string) {
	t.Helper()
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}
