// Package config loads and validates settings.json.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/pemistahl/lingua-go"
	"golang.org/x/text/language"

	"xlate/internal/langs"
)

// Config is the validated configuration.
type Config struct {
	PrimaryLang      language.Tag
	SecondaryLang    language.Tag
	FrequentLangs    []language.Tag
	OutsideThreshold float64
	Timeout          time.Duration
	History          bool
	Services         map[string]ServiceConfig
}

// ServiceConfig is the configuration of one named service.
type ServiceConfig struct {
	Name        string
	Type        string // google, deepl, youdao, openai-compatible
	Enabled     bool
	Timeout     time.Duration     // service value or the top-level value
	Fields      map[string]string // api_key, app_id, base_url, model, prompt, ...
	Temperature *float64          // openai-compatible only; nil means omit
}

// Service types.
const (
	TypeGoogle = "google"
	TypeDeepL  = "deepl"
	TypeYoudao = "youdao"
	TypeOpenAI = "openai-compatible"
)

// requiredFields lists the fields each type needs, which also defines the
// known types.
var requiredFields = map[string][]string{
	TypeGoogle: {"api_key"},
	TypeDeepL:  {"api_key"},
	TypeYoudao: {"app_id", "app_secret"},
	TypeOpenAI: {"base_url", "model"},
}

// envFields are string fields that may come from the environment even when
// absent from the file.
var envFields = []string{"api_key", "app_id", "app_secret", "base_url", "model", "prompt"}

type rawConfig struct {
	PrimaryLang      string                     `json:"primary_lang"`
	SecondaryLang    string                     `json:"secondary_lang"`
	FrequentLangs    []string                   `json:"frequent_langs"`
	OutsideThreshold *float64                   `json:"outside_threshold"`
	Timeout          *Duration                  `json:"timeout"`
	History          *bool                      `json:"history"`
	Services         map[string]json.RawMessage `json:"services"`
}

// Load reads, decodes and validates the config at path. getenv supplies
// <SERVICE>_<FIELD> overrides.
func Load(path string, getenv func(string) string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("config file not found: %s", path)
		}
		return nil, fmt.Errorf("reading config: %w", err)
	}
	var raw rawConfig
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	cfg := &Config{
		OutsideThreshold: 0.5,
		Timeout:          10 * time.Second,
		History:          true,
		Services:         map[string]ServiceConfig{},
	}
	if raw.OutsideThreshold != nil {
		cfg.OutsideThreshold = *raw.OutsideThreshold
	}
	if raw.Timeout != nil {
		cfg.Timeout = raw.Timeout.Duration
	}
	if raw.History != nil {
		cfg.History = *raw.History
	}

	var errs []error
	cfg.PrimaryLang = parseLang("primary_lang", raw.PrimaryLang, &errs)
	cfg.SecondaryLang = parseLang("secondary_lang", raw.SecondaryLang, &errs)
	for _, s := range raw.FrequentLangs {
		if t := parseLang("frequent_langs", s, &errs); t != language.Und {
			cfg.FrequentLangs = append(cfg.FrequentLangs, t)
		}
	}
	if langs.SameBase(cfg.PrimaryLang, cfg.SecondaryLang) {
		errs = append(errs, fmt.Errorf("primary_lang %q and secondary_lang %q must have different base languages", raw.PrimaryLang, raw.SecondaryLang))
	}
	if cfg.OutsideThreshold <= 0 || cfg.OutsideThreshold > 1 {
		errs = append(errs, fmt.Errorf("outside_threshold must satisfy 0 < t <= 1, got %v", cfg.OutsideThreshold))
	}
	if cfg.Timeout <= 0 {
		errs = append(errs, fmt.Errorf("timeout must be positive, got %s", cfg.Timeout))
	}

	enabled := 0
	for name, msg := range raw.Services {
		sc, err := decodeService(name, msg, cfg.Timeout, getenv)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		errs = append(errs, validateService(sc)...)
		if sc.Enabled {
			enabled++
		}
		cfg.Services[name] = sc
	}
	if enabled == 0 {
		errs = append(errs, errors.New("no enabled services"))
	}

	if len(errs) > 0 {
		return nil, fmt.Errorf("%s: invalid config:\n%w", path, errors.Join(errs...))
	}
	return cfg, nil
}

// parseLang parses a configured language, which must be present, valid and
// supported by lingua. Problems are appended to errs and Und is returned.
func parseLang(field, s string, errs *[]error) language.Tag {
	if strings.TrimSpace(s) == "" {
		*errs = append(*errs, fmt.Errorf("%s is required", field))
		return language.Und
	}
	tag, auto, err := langs.ParseLang(s)
	if err != nil || auto {
		*errs = append(*errs, fmt.Errorf("%s: invalid language code %q", field, s))
		return language.Und
	}
	if langs.ToLingua(tag) == lingua.Unknown {
		hint := ""
		switch base, _ := tag.Base(); base.String() {
		case "no":
			hint = `; use "nb" (Bokmal) or "nn" (Nynorsk) for Norwegian`
		case "yue":
			hint = "; Cantonese is not supported"
		}
		*errs = append(*errs, fmt.Errorf("%s: language %q is not supported by language detection%s", field, s, hint))
		return language.Und
	}
	return tag
}

func decodeService(name string, msg json.RawMessage, defTimeout time.Duration, getenv func(string) string) (ServiceConfig, error) {
	sc := ServiceConfig{Name: name, Enabled: true, Timeout: defTimeout, Fields: map[string]string{}}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(msg, &fields); err != nil {
		return sc, fmt.Errorf("services.%s: %w", name, err)
	}
	zero := 0.0
	sc.Temperature = &zero
	for key, v := range fields {
		var err error
		switch key {
		case "type":
			err = json.Unmarshal(v, &sc.Type)
		case "enabled":
			err = json.Unmarshal(v, &sc.Enabled)
		case "timeout":
			var d Duration
			if err = json.Unmarshal(v, &d); err == nil {
				sc.Timeout = d.Duration
			}
		case "temperature":
			if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
				sc.Temperature = nil
			} else {
				var f float64
				if err = json.Unmarshal(v, &f); err == nil {
					sc.Temperature = &f
				}
			}
		default:
			var s string
			if err = json.Unmarshal(v, &s); err == nil {
				sc.Fields[key] = s
			} else {
				err = errors.New("must be a string")
			}
		}
		if err != nil {
			return sc, fmt.Errorf("services.%s.%s: %w", name, key, err)
		}
	}
	if sc.Type == "" {
		if _, ok := requiredFields[name]; !ok || name == TypeOpenAI {
			return sc, fmt.Errorf("services.%s: type is required (google, deepl, youdao or openai-compatible)", name)
		}
		sc.Type = name
	}
	for _, field := range append(slices.Collect(maps.Keys(sc.Fields)), envFields...) {
		if v := getenv(EnvName(name, field)); v != "" {
			sc.Fields[field] = v
		}
	}
	return sc, nil
}

func validateService(sc ServiceConfig) []error {
	required, ok := requiredFields[sc.Type]
	if !ok {
		return []error{fmt.Errorf("services.%s: unknown type %q", sc.Name, sc.Type)}
	}
	var errs []error
	if sc.Timeout <= 0 {
		errs = append(errs, fmt.Errorf("services.%s.timeout must be positive, got %s", sc.Name, sc.Timeout))
	}
	if sc.Enabled {
		errs = append(errs, sc.missingFields(required)...)
	}
	return errs
}

// CheckRequired reports the required fields sc lacks. Load checks them only
// for enabled services, so callers must check a disabled service before
// using it.
func (sc ServiceConfig) CheckRequired() error {
	return errors.Join(sc.missingFields(requiredFields[sc.Type])...)
}

func (sc ServiceConfig) missingFields(required []string) []error {
	var errs []error
	for _, f := range required {
		if sc.Fields[f] == "" {
			errs = append(errs, fmt.Errorf("services.%s: %s is required (or set %s)", sc.Name, f, EnvName(sc.Name, f)))
		}
	}
	return errs
}

// EnvName is the environment variable that overrides field of service.
func EnvName(service, field string) string {
	return envPart(service) + "_" + envPart(field)
}

func envPart(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z':
			return r - 'a' + 'A'
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		}
		return '_'
	}, s)
}

// Candidates returns the detection candidates in priority order: primary,
// secondary, then frequent languages, deduplicated by lingua language.
func (c *Config) Candidates() []language.Tag {
	var out []language.Tag
	seen := map[lingua.Language]bool{}
	for _, t := range append([]language.Tag{c.PrimaryLang, c.SecondaryLang}, c.FrequentLangs...) {
		l := langs.ToLingua(t)
		if l == lingua.Unknown || seen[l] {
			continue
		}
		seen[l] = true
		out = append(out, t)
	}
	return out
}
