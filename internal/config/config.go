// Package config loads the TOML config file. Every field has a default, so
// Torget runs with no config file at all.
package config

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/klppl/torget/internal/source"
)

// Config is the whole config file.
type Config struct {
	Listen         string        `toml:"listen"`           // HTTP listen address
	BaseURL        string        `toml:"base_url"`         // public absolute URL, e.g. "https://torget.example"; "" = relative links only
	DB             string        `toml:"db"`               // SQLite file path
	UserAgent      string        `toml:"user_agent"`       // sent on every fetch; include a contact URL
	RetentionDays  int           `toml:"retention_days"`   // prune items older than this
	PruneInterval  time.Duration `toml:"prune_interval"`   // how often the prune job runs
	DefaultPoll    time.Duration `toml:"default_interval"` // poll interval for sources that set none
	FetchTimeout   time.Duration `toml:"fetch_timeout"`    // per-request timeout
	MaxConcurrency int           `toml:"max_concurrency"`  // simultaneous fetches
	Fuzzy          bool          `toml:"fuzzy"`            // group similar titles across sites (default true)
	Sources        []Source      `toml:"source"`
}

// Source is one [[source]] table.
type Source struct {
	Name     string        `toml:"name"`
	Kind     string        `toml:"kind"`
	URL      string        `toml:"url"`
	Interval time.Duration `toml:"interval"`
	Enabled  *bool         `toml:"enabled"` // nil = true
	Limit    int           `toml:"limit"`
	Label    string        `toml:"label"`  // display name; default from the source name
	Short    string        `toml:"short"`  // badge text; default from the source name
	Weight   float64       `toml:"weight"` // rank weight in (0, 10]; 0 = unset = 1 (0.5 = half as important)
}

// knownLabels gives display names for the default source names.
var knownLabels = map[string][2]string{
	"hn":        {"Hacker News", "HN"},
	"lobsters":  {"Lobsters", "L"},
	"tildenews": {"tilde.news", "~"},
	"tildes":    {"Tildes", "T"},
	"lesswrong": {"LessWrong", "LW"},
	"feber":     {"Feber", "F"},
}

// DefaultSources is used when the config file lists no [[source]] tables.
func DefaultSources() []Source {
	return []Source{
		{Name: "hn", Kind: "hn"},
		{Name: "lobsters", Kind: "lobsters", URL: "https://lobste.rs"},
		{Name: "tildenews", Kind: "lobsters", URL: "https://tilde.news"},
		{Name: "tildes", Kind: "tildes"},
		{Name: "lesswrong", Kind: "lesswrong"},
		// Feber is an editorial feed in plain chronological order: every post
		// is "on the front page" and there are no votes, so its sightings say
		// less about importance than a voted front page does. Half weight.
		{Name: "feber", Kind: "feber", Weight: 0.5},
	}
}

// Default file names, and the names Torget used while it was called Sålla.
const (
	DefaultPath = "torget.toml"
	DefaultDB   = "torget.db"
	LegacyPath  = "salla.toml"
	LegacyDB    = "salla.db"
)

// ResolvePath picks the config file to load. When the -config flag was not
// given (explicit false), path is DefaultPath and it does not exist but
// LegacyPath does, it returns LegacyPath and legacy true.
func ResolvePath(path string, explicit bool) (string, bool) {
	if explicit || path != DefaultPath || exists(path) || !exists(LegacyPath) {
		return path, false
	}
	return LegacyPath, true
}

// ResolveDB applies the same fallback to the database: when c.DB is the
// default DefaultDB, it does not exist and LegacyDB does, it switches c.DB to
// LegacyDB and reports true. Files are never renamed.
func (c *Config) ResolveDB() bool {
	if c.DB != DefaultDB || exists(DefaultDB) || !exists(LegacyDB) {
		return false
	}
	c.DB = LegacyDB
	return true
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// Default returns the built-in configuration.
func Default() Config {
	return Config{
		Listen:         ":8080",
		DB:             DefaultDB,
		UserAgent:      "Torget/0.1 (+https://github.com/klppl/torget)",
		RetentionDays:  14,
		PruneInterval:  time.Hour,
		DefaultPoll:    12 * time.Minute,
		FetchTimeout:   20 * time.Second,
		MaxConcurrency: 3,
		Fuzzy:          true,
		Sources:        DefaultSources(),
	}
}

// Load reads path on top of the defaults. An empty path, or a path that does
// not exist when it is the default name, yields Default().
func Load(path string, mustExist bool) (Config, error) {
	cfg := Default()
	if path == "" {
		return cfg, cfg.Validate()
	}
	if _, err := os.Stat(path); os.IsNotExist(err) && !mustExist {
		return cfg, cfg.Validate()
	}
	cfg.Sources = nil
	md, err := toml.DecodeFile(path, &cfg)
	if err != nil {
		return cfg, fmt.Errorf("config %s: %w", path, err)
	}
	if und := md.Undecoded(); len(und) > 0 {
		return cfg, fmt.Errorf("config %s: unknown keys %q", path, und)
	}
	if len(cfg.Sources) == 0 {
		cfg.Sources = DefaultSources()
	}
	return cfg, cfg.Validate()
}

// Validate checks values and fills per-source defaults.
func (c *Config) Validate() error {
	if c.RetentionDays < 1 {
		return fmt.Errorf("retention_days must be >= 1")
	}
	if c.MaxConcurrency < 1 {
		c.MaxConcurrency = 1
	}
	if c.BaseURL != "" {
		u, err := url.Parse(c.BaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("base_url %q: must be an absolute http(s) URL", c.BaseURL)
		}
		c.BaseURL = strings.TrimRight(c.BaseURL, "/")
	}
	seen := map[string]bool{}
	for i := range c.Sources {
		s := &c.Sources[i]
		if s.Name == "" {
			s.Name = s.Kind
		}
		if s.Kind == "" {
			return fmt.Errorf("source %q: kind is required", s.Name)
		}
		if seen[s.Name] {
			return fmt.Errorf("source %q: duplicate name", s.Name)
		}
		seen[s.Name] = true
		if l, ok := knownLabels[s.Name]; ok {
			if s.Label == "" {
				s.Label = l[0]
			}
			if s.Short == "" {
				s.Short = l[1]
			}
		}
		if s.Label == "" {
			s.Label = s.Name
		}
		if s.Short == "" {
			s.Short = s.Name
		}
		if s.Interval == 0 {
			s.Interval = c.DefaultPoll
		}
		if s.Interval < time.Minute {
			return fmt.Errorf("source %q: interval %s is below 1m", s.Name, s.Interval)
		}
		if s.Weight == 0 {
			s.Weight = 1
		}
		if !(s.Weight > 0 && s.Weight <= 10) { // also rejects NaN
			return fmt.Errorf("source %q: weight %v must be in (0, 10]", s.Name, s.Weight)
		}
	}
	return nil
}

// SourceConfigs converts to the adapter-facing configs.
func (c *Config) SourceConfigs() []source.Config {
	out := make([]source.Config, 0, len(c.Sources))
	for _, s := range c.Sources {
		out = append(out, source.Config{
			Name: s.Name, Kind: s.Kind, URL: s.URL, Interval: s.Interval,
			Enabled: s.Enabled == nil || *s.Enabled, Limit: s.Limit,
		})
	}
	return out
}
