// Package config loads the declarative capacity model: which sources exist,
// which resources they feed, and how each resource's water level is evaluated.
//
// The file is intentionally boring YAML. It is the contract an operator edits;
// Go code should not need to change when a new namespace, VM or database is
// added.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Version is the schema version. Only version 1 is accepted today.
const Version = 1

// Config is the root of capacity.yaml.
type Config struct {
	Version   int        `yaml:"version"`
	Sources   []Source   `yaml:"sources"`
	Resources []Resource `yaml:"resources"`
}

// Source is a read-only system that provides metrics.
type Source struct {
	ID          string `yaml:"id"`
	Name        string `yaml:"name"`
	Kind        string `yaml:"kind"` // prometheus | victoriametrics
	URL         string `yaml:"url"`
	UsernameEnv string `yaml:"usernameEnv"`
	PasswordEnv string `yaml:"passwordEnv"`
	Timeout     string `yaml:"timeout"`
}

// Resource is one capacity-bearing object and, optionally, the query that
// measures it. A resource without a source is inventory-only and evaluates to
// unknown until a metric source is attached.
type Resource struct {
	ID           string    `yaml:"id"`
	Name         string    `yaml:"name"`
	Domain       string    `yaml:"domain"`
	Type         string    `yaml:"type"`
	Org          Org       `yaml:"org"`
	Owner        string    `yaml:"owner"`
	Total        float64   `yaml:"total"`
	Allocated    float64   `yaml:"allocated"`
	Unit         string    `yaml:"unit"`
	Tags         []string  `yaml:"tags"`
	Threshold    Threshold `yaml:"threshold"`
	SafetyMargin float64   `yaml:"safetyMargin"`
	Source       string    `yaml:"source"`
	Query        string    `yaml:"query"`
	Window       string    `yaml:"window"`
	Step         string    `yaml:"step"`
}

type Org struct {
	Group   string `yaml:"group"`
	Project string `yaml:"project"`
	Env     string `yaml:"env"`
	Module  string `yaml:"module"`
}

type Threshold struct {
	Low                float64 `yaml:"low"`
	High               float64 `yaml:"high"`
	TargetHeadroomDays int     `yaml:"targetHeadroomDays"`
}

// Load reads and validates a config file. Unknown fields are rejected so a
// typo such as `thresold` cannot silently fall back to defaults.
func Load(path string) (*Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var cfg Config
	dec := yaml.NewDecoder(f)
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	cfg.applyDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("validate %s: %w", path, err)
	}
	return &cfg, nil
}

func (c *Config) applyDefaults() {
	if c.Version == 0 {
		c.Version = Version
	}
	for i := range c.Sources {
		s := &c.Sources[i]
		if s.Kind == "" {
			s.Kind = "prometheus"
		}
		if s.Name == "" {
			s.Name = s.ID
		}
		if s.Timeout == "" {
			s.Timeout = "12s"
		}
	}
	for i := range c.Resources {
		r := &c.Resources[i]
		if r.Window == "" {
			r.Window = "30d"
		}
		if r.Step == "" {
			r.Step = "1h"
		}
		if r.Threshold.Low == 0 && r.Threshold.High == 0 {
			r.Threshold.Low = 40
			r.Threshold.High = 80
		}
		if r.Threshold.TargetHeadroomDays == 0 {
			r.Threshold.TargetHeadroomDays = 30
		}
		if r.SafetyMargin == 0 {
			r.SafetyMargin = 0.9
		}
	}
}

// Validate checks the structural invariants that would otherwise fail late,
// during a query, with a less useful error.
func (c *Config) Validate() error {
	if c.Version != Version {
		return fmt.Errorf("unsupported version %d (want %d)", c.Version, Version)
	}
	if len(c.Resources) == 0 {
		return errors.New("no resources defined")
	}

	sourceIDs := map[string]struct{}{}
	for i, s := range c.Sources {
		prefix := fmt.Sprintf("sources[%d]", i)
		if strings.TrimSpace(s.ID) == "" {
			return fmt.Errorf("%s: id is required", prefix)
		}
		if _, ok := sourceIDs[s.ID]; ok {
			return fmt.Errorf("%s: duplicate id %q", prefix, s.ID)
		}
		sourceIDs[s.ID] = struct{}{}
		if s.URL == "" {
			return fmt.Errorf("%s (%s): url is required", prefix, s.ID)
		}
		switch s.Kind {
		case "prometheus", "victoriametrics":
		default:
			return fmt.Errorf("%s (%s): unsupported kind %q", prefix, s.ID, s.Kind)
		}
		if _, err := s.TimeoutDuration(); err != nil {
			return fmt.Errorf("%s (%s): timeout: %w", prefix, s.ID, err)
		}
	}

	resourceIDs := map[string]struct{}{}
	for i, r := range c.Resources {
		prefix := fmt.Sprintf("resources[%d]", i)
		if strings.TrimSpace(r.ID) == "" {
			return fmt.Errorf("%s: id is required", prefix)
		}
		if _, ok := resourceIDs[r.ID]; ok {
			return fmt.Errorf("%s: duplicate id %q", prefix, r.ID)
		}
		resourceIDs[r.ID] = struct{}{}
		if strings.TrimSpace(r.Name) == "" {
			return fmt.Errorf("%s (%s): name is required", prefix, r.ID)
		}
		if strings.TrimSpace(r.Domain) == "" {
			return fmt.Errorf("%s (%s): domain is required", prefix, r.ID)
		}
		if strings.TrimSpace(r.Type) == "" {
			return fmt.Errorf("%s (%s): type is required", prefix, r.ID)
		}
		if r.Total <= 0 {
			return fmt.Errorf("%s (%s): total must be positive", prefix, r.ID)
		}
		if r.Allocated < 0 {
			return fmt.Errorf("%s (%s): allocated must not be negative", prefix, r.ID)
		}
		if strings.TrimSpace(r.Unit) == "" {
			return fmt.Errorf("%s (%s): unit is required", prefix, r.ID)
		}
		if r.Threshold.Low < 0 || r.Threshold.High > 100 || r.Threshold.Low >= r.Threshold.High {
			return fmt.Errorf("%s (%s): threshold must satisfy 0 <= low < high <= 100", prefix, r.ID)
		}
		if r.Threshold.TargetHeadroomDays <= 0 {
			return fmt.Errorf("%s (%s): targetHeadroomDays must be positive", prefix, r.ID)
		}
		if r.SafetyMargin <= 0 || r.SafetyMargin > 1 {
			return fmt.Errorf("%s (%s): safetyMargin must be in (0, 1]", prefix, r.ID)
		}
		if r.Source == "" && strings.TrimSpace(r.Query) != "" {
			return fmt.Errorf("%s (%s): query requires a source", prefix, r.ID)
		}
		if r.Source != "" {
			if _, ok := sourceIDs[r.Source]; !ok {
				return fmt.Errorf("%s (%s): unknown source %q", prefix, r.ID, r.Source)
			}
			if strings.TrimSpace(r.Query) == "" {
				return fmt.Errorf("%s (%s): query is required for source %q", prefix, r.ID, r.Source)
			}
		}
		window, err := ParseWindow(r.Window)
		if err != nil {
			return fmt.Errorf("%s (%s): window: %w", prefix, r.ID, err)
		}
		step, err := ParseWindow(r.Step)
		if err != nil {
			return fmt.Errorf("%s (%s): step: %w", prefix, r.ID, err)
		}
		if window <= 0 || step <= 0 {
			return fmt.Errorf("%s (%s): window and step must be positive", prefix, r.ID)
		}
		if step > window {
			return fmt.Errorf("%s (%s): step %s is larger than window %s", prefix, r.ID, r.Step, r.Window)
		}
		if points := int(window/step) + 1; points > 10000 {
			return fmt.Errorf("%s (%s): window/step yields %d points; keep it under 10000", prefix, r.ID, points)
		}
	}
	return nil
}

// SourceByID returns the source with the given id.
func (c *Config) SourceByID(id string) (Source, bool) {
	for _, s := range c.Sources {
		if s.ID == id {
			return s, true
		}
	}
	return Source{}, false
}

func (s Source) TimeoutDuration() (time.Duration, error) {
	return ParseWindow(s.Timeout)
}

// ParseWindow accepts Go durations plus a day suffix, because capacity
// windows are usually written as 30d rather than 720h.
func ParseWindow(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(strings.ToLower(raw))
	if raw == "" {
		return 0, errors.New("empty duration")
	}
	if strings.HasSuffix(raw, "d") {
		n, err := strconv.ParseFloat(strings.TrimSuffix(raw, "d"), 64)
		if err != nil {
			return 0, fmt.Errorf("parse %q: %w", raw, err)
		}
		return time.Duration(n * 24 * float64(time.Hour)), nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("parse %q: %w", raw, err)
	}
	return d, nil
}
