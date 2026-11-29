package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/language"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func load(t *testing.T, body string, env map[string]string) (*Config, error) {
	t.Helper()
	return Load(writeConfig(t, body), envMap(env))
}

func mustLoad(t *testing.T, body string, env map[string]string) *Config {
	t.Helper()
	cfg, err := load(t, body, env)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return cfg
}

const minimal = `{
  "primary_lang": "zh-Hans",
  "secondary_lang": "en",
  "services": {
    "google": {"api_key": "test-key"},
    "local-llm": {"type": "openai-compatible", "base_url": "http://localhost:11434/v1", "model": "m"}
  }
}`

func TestLoadDefaults(t *testing.T) {
	cfg := mustLoad(t, minimal, nil)
	if cfg.OutsideThreshold != 0.5 || cfg.Timeout != 10*time.Second || !cfg.History {
		t.Errorf("defaults: threshold %v, timeout %s, history %v", cfg.OutsideThreshold, cfg.Timeout, cfg.History)
	}
	if cfg.PrimaryLang.String() != "zh-Hans" || cfg.SecondaryLang != language.English {
		t.Errorf("langs: %s, %s", cfg.PrimaryLang, cfg.SecondaryLang)
	}
	g := cfg.Services["google"]
	if g.Type != TypeGoogle || !g.Enabled || g.Timeout != 10*time.Second || g.Fields["api_key"] != "test-key" {
		t.Errorf("google: %+v", g)
	}
	l := cfg.Services["local-llm"]
	if l.Temperature == nil || *l.Temperature != 0 {
		t.Errorf("temperature default: %v", l.Temperature)
	}
}

func TestLoadTypeInference(t *testing.T) {
	_, err := load(t, `{"primary_lang":"zh-Hans","secondary_lang":"en","services":{"local-llm":{"base_url":"http://x","model":"m"}}}`, nil)
	if err == nil || !strings.Contains(err.Error(), "local-llm") || !strings.Contains(err.Error(), "type is required") {
		t.Errorf("want type error for local-llm, got %v", err)
	}
}

func TestLoadTwoOpenAIServices(t *testing.T) {
	cfg := mustLoad(t, `{"primary_lang":"zh-Hans","secondary_lang":"en","services":{
		"a":{"type":"openai-compatible","base_url":"http://a","model":"m1"},
		"b":{"type":"openai-compatible","base_url":"http://b","model":"m2"}}}`, nil)
	if cfg.Services["a"].Fields["base_url"] != "http://a" || cfg.Services["b"].Fields["model"] != "m2" {
		t.Errorf("services: %+v", cfg.Services)
	}
}

func TestLoadTemperature(t *testing.T) {
	ptr := func(f float64) *float64 { return &f }
	tests := []struct {
		field string
		want  *float64
	}{
		{`"temperature": null,`, nil},
		{``, ptr(0)},
		{`"temperature": 0.3,`, ptr(0.3)},
	}
	for _, tt := range tests {
		cfg := mustLoad(t, `{"primary_lang":"zh-Hans","secondary_lang":"en","services":{
			"llm":{`+tt.field+`"type":"openai-compatible","base_url":"http://a","model":"m"}}}`, nil)
		got := cfg.Services["llm"].Temperature
		if (got == nil) != (tt.want == nil) || (got != nil && *got != *tt.want) {
			t.Errorf("%q: got %v, want %v", tt.field, got, tt.want)
		}
	}
}

func TestLoadServiceTimeout(t *testing.T) {
	cfg := mustLoad(t, `{"primary_lang":"zh-Hans","secondary_lang":"en","timeout":"5s","services":{
		"google":{"api_key":"test-key","timeout":"2s"},"deepl":{"api_key":"test-key"}}}`, nil)
	if got := cfg.Services["google"].Timeout; got != 2*time.Second {
		t.Errorf("google timeout %s", got)
	}
	if got := cfg.Services["deepl"].Timeout; got != 5*time.Second {
		t.Errorf("deepl timeout %s", got)
	}
}

func TestLoadEnvOverrides(t *testing.T) {
	cfg := mustLoad(t, `{"primary_lang":"zh-Hans","secondary_lang":"en","services":{
		"deepl":{},
		"local-llm":{"type":"openai-compatible","base_url":"http://file","model":"m"}}}`,
		map[string]string{
			"XLATE_DEEPL_API_KEY":      "test-key",
			"XLATE_LOCAL_LLM_BASE_URL": "http://env",
		})
	if got := cfg.Services["deepl"].Fields["api_key"]; got != "test-key" {
		t.Errorf("deepl api_key %q", got)
	}
	if got := cfg.Services["local-llm"].Fields["base_url"]; got != "http://env" {
		t.Errorf("local-llm base_url %q", got)
	}
}

func TestLoadValidation(t *testing.T) {
	tests := []struct {
		name, body, want string
	}{
		{"missing primary", `{"secondary_lang":"en","services":{"google":{"api_key":"k"}}}`, "primary_lang is required"},
		{"same base", `{"primary_lang":"zh-Hans","secondary_lang":"zh-Hant","services":{"google":{"api_key":"k"}}}`, "different base languages"},
		{"norwegian", `{"primary_lang":"zh-Hans","secondary_lang":"en","frequent_langs":["no"],"services":{"google":{"api_key":"k"}}}`, `"nb" (Bokmal) or "nn"`},
		{"cantonese", `{"primary_lang":"zh-Hans","secondary_lang":"en","frequent_langs":["yue"],"services":{"google":{"api_key":"k"}}}`, "Cantonese"},
		{"bad tag", `{"primary_lang":"zh-Hans","secondary_lang":"en","frequent_langs":["not a tag!"],"services":{"google":{"api_key":"k"}}}`, "invalid language code"},
		{"threshold 0", `{"primary_lang":"zh-Hans","secondary_lang":"en","outside_threshold":0,"services":{"google":{"api_key":"k"}}}`, "outside_threshold"},
		{"threshold 1.5", `{"primary_lang":"zh-Hans","secondary_lang":"en","outside_threshold":1.5,"services":{"google":{"api_key":"k"}}}`, "outside_threshold"},
		{"negative timeout", `{"primary_lang":"zh-Hans","secondary_lang":"en","timeout":"-1s","services":{"google":{"api_key":"k"}}}`, "timeout must be positive"},
		{"all disabled", `{"primary_lang":"zh-Hans","secondary_lang":"en","services":{"google":{"api_key":"k","enabled":false}}}`, "no enabled services"},
		{"youdao secret", `{"primary_lang":"zh-Hans","secondary_lang":"en","services":{"youdao":{"app_id":"app-id-123"}}}`, "app_secret is required"},
		{"unknown type", `{"primary_lang":"zh-Hans","secondary_lang":"en","services":{"x":{"type":"bing"}}}`, `unknown type "bing"`},
	}
	for _, tt := range tests {
		_, err := load(t, tt.body, nil)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: want error containing %q, got %v", tt.name, tt.want, err)
		}
	}
}

func TestLoadEnvSatisfiesRequired(t *testing.T) {
	body := `{"primary_lang":"zh-Hans","secondary_lang":"en","services":{"youdao":{"app_id":"app-id-123"}}}`
	cfg := mustLoad(t, body, map[string]string{"XLATE_YOUDAO_APP_SECRET": "secret-xyz"})
	if got := cfg.Services["youdao"].Fields["app_secret"]; got != "secret-xyz" {
		t.Errorf("app_secret %q", got)
	}
}

func TestLoadMultipleProblems(t *testing.T) {
	_, err := load(t, `{"secondary_lang":"en","outside_threshold":2,"services":{"youdao":{}}}`, nil)
	if err == nil {
		t.Fatal("want error")
	}
	for _, want := range []string{"primary_lang is required", "outside_threshold", "app_id is required", "app_secret is required"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q missing %q", err, want)
		}
	}
}

func TestLoadMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nope", "settings.json")
	_, err := Load(path, envMap(nil))
	if err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("want error naming %s, got %v", path, err)
	}
}

func TestCandidates(t *testing.T) {
	cfg := mustLoad(t, `{"primary_lang":"zh-Hans","secondary_lang":"en","frequent_langs":["ja","en","zh-Hant","fr"],
		"services":{"google":{"api_key":"k"}}}`, nil)
	var got []string
	for _, c := range cfg.Candidates() {
		got = append(got, c.String())
	}
	if want := []string{"zh-Hans", "en", "ja", "fr"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
