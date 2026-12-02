package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/text/language"

	"xlate/internal/config"
	"xlate/internal/service"
)

// fakeService is configured through its fields: translation, error, delay.
type fakeService struct {
	name, translation, err string
	delay                  time.Duration
	queries                *recorder
}

type recorder struct {
	mu sync.Mutex
	qs []string
}

func (f fakeService) Name() string { return f.name }

func (f fakeService) Translate(ctx context.Context, text string, source, target language.Tag) (string, error) {
	f.queries.mu.Lock()
	f.queries.qs = append(f.queries.qs, text)
	f.queries.mu.Unlock()
	select {
	case <-time.After(f.delay):
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if f.err != "" {
		return "", errors.New(f.err)
	}
	return f.translation, nil
}

// streamingFake emits its chunks, then returns their concatenation (and
// error, if set).
type streamingFake struct {
	fakeService
	chunks []string
}

func (f streamingFake) TranslateStream(ctx context.Context, text string, source, target language.Tag, emit func(string)) (string, error) {
	for _, c := range f.chunks {
		emit(c)
	}
	if f.err != "" {
		return "", errors.New(f.err)
	}
	return strings.Join(f.chunks, ""), nil
}

// testRegistry binds the openai-compatible type (which config validation
// accepts) to the fake. A "chunks" field ("|"-separated) makes it stream.
func testRegistry(rec *recorder) service.Registry {
	return service.Registry{config.TypeOpenAI: func(cfg config.ServiceConfig, _ *http.Client) (service.Service, error) {
		d, _ := time.ParseDuration(cfg.Fields["delay"])
		f := fakeService{cfg.Name, cfg.Fields["translation"], cfg.Fields["error"], d, rec}
		if c := cfg.Fields["chunks"]; c != "" {
			return streamingFake{f, strings.Split(c, "|")}, nil
		}
		return f, nil
	}}
}

func fakeCfg(fields string) string {
	return `{"type":"openai-compatible","base_url":"http://unused","model":"m"` + fields + `}`
}

type env struct {
	dir, cfgPath string
	vars         map[string]string
	rec          *recorder
}

func newEnv(t *testing.T, extra, services string) *env {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	body := `{"primary_lang":"zh-Hans","secondary_lang":"en"` + extra + `,"services":{` + services + `}}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return &env{
		dir:     dir,
		cfgPath: path,
		vars:    map[string]string{"HOME": dir, "XDG_DATA_HOME": filepath.Join(dir, "data")},
		rec:     &recorder{},
	}
}

func defaultEnv(t *testing.T) *env {
	return newEnv(t, "", `"a":`+fakeCfg(`,"translation":"A"`))
}

func (e *env) historyPath() string { return filepath.Join(e.dir, "data", "xlate", "history.jsonl") }

type result struct {
	code           int
	stdout, stderr string
	out            output
}

func (e *env) run(t *testing.T, stdin string, tty bool, args ...string) result {
	t.Helper()
	var stdout, stderr bytes.Buffer
	args = append([]string{"--config", e.cfgPath}, args...)
	code := run(args, strings.NewReader(stdin), &stdout, &stderr, func(k string) string { return e.vars[k] }, tty, testRegistry(e.rec))
	r := result{code: code, stdout: stdout.String(), stderr: stderr.String()}
	if r.stdout != "" && !slices.Contains(args, "--stream") {
		if err := json.Unmarshal(stdout.Bytes(), &r.out); err != nil {
			t.Fatalf("stdout is not JSON: %q", r.stdout)
		}
	}
	return r
}

func serviceOrder(o output) []string {
	var names []string
	for _, r := range o.Translations {
		names = append(names, r.Service)
	}
	return names
}

func TestFlagsAfterQuery(t *testing.T) {
	r := defaultEnv(t).run(t, "", false, "hello", "-s", "en", "-t", "ja")
	if r.code != 0 || r.out.SourceLang != "en" || r.out.TargetLang != "ja" {
		t.Errorf("got %d %+v %s", r.code, r.out, r.stderr)
	}
}

func TestUsageErrors(t *testing.T) {
	e := newEnv(t, "", `"a":`+fakeCfg(`,"translation":"A"`)+`,"c":`+fakeCfg(`,"enabled":false`)+`,"d":{"type":"google","enabled":false}`)
	tests := []struct {
		name, stdin, want string
		args              []string
	}{
		{"two args", "", "quote", []string{"a", "b"}},
		{"blank stdin", "\n  \n", "empty query", nil},
		{"bad flag", "", "bogus", []string{"--bogus", "x"}},
		{"unknown service", "", "unknown service", []string{"--services", "nope", "x"}},
		{"incomplete disabled service", "", "services.d: api_key is required", []string{"--services", "d", "x"}},
		{"bad source", "", "source_lang", []string{"-s", "not a tag!", "x"}},
	}
	for _, tt := range tests {
		r := e.run(t, tt.stdin, false, tt.args...)
		if r.code != 2 || r.stdout != "" || !strings.Contains(r.stderr, tt.want) {
			t.Errorf("%s: code %d, stdout %q, stderr %q", tt.name, r.code, r.stdout, r.stderr)
		}
	}
	if _, err := os.Stat(e.historyPath()); !os.IsNotExist(err) {
		t.Errorf("usage errors wrote history: %v", err)
	}
}

func TestMissingConfig(t *testing.T) {
	e := defaultEnv(t)
	e.cfgPath = filepath.Join(e.dir, "missing.json")
	r := e.run(t, "", false, "x")
	if r.code != 2 || r.stdout != "" || !strings.Contains(r.stderr, e.cfgPath) {
		t.Errorf("code %d, stderr %q", r.code, r.stderr)
	}
}

func TestStdinQuery(t *testing.T) {
	e := defaultEnv(t)
	r := e.run(t, "hello\n", false, "-s", "en")
	if r.code != 0 || len(e.rec.qs) != 1 || e.rec.qs[0] != "hello" {
		t.Errorf("code %d, queries %q", r.code, e.rec.qs)
	}
}

func TestServiceOrder(t *testing.T) {
	e := newEnv(t, "", `"b":`+fakeCfg(`,"translation":"B"`)+`,"a":`+fakeCfg(`,"translation":"A","delay":"30ms"`)+`,"c":`+fakeCfg(`,"enabled":false`))
	if got := serviceOrder(e.run(t, "", false, "-s", "en", "--services", "b,a,b", "x").out); !reflect.DeepEqual(got, []string{"b", "a"}) {
		t.Errorf("--services b,a: %v", got)
	}
	if got := serviceOrder(e.run(t, "", false, "-s", "en", "x").out); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("default: %v", got)
	}
	if got := serviceOrder(e.run(t, "", false, "-s", "en", "--services", "c,a", "x").out); !reflect.DeepEqual(got, []string{"c", "a"}) {
		t.Errorf("--services c,a with c disabled: %v", got)
	}
}

func TestTargetSelection(t *testing.T) {
	e := defaultEnv(t)
	if r := e.run(t, "", false, "-s", "zh-Hans", "x"); r.out.TargetLang != "en" {
		t.Errorf("zh-Hans source: %s", r.out.TargetLang)
	}
	if r := e.run(t, "", false, "-s", "de", "x"); r.out.TargetLang != "zh-Hans" {
		t.Errorf("de source: %s", r.out.TargetLang)
	}
}

func TestPartialAndTotalFailure(t *testing.T) {
	e := newEnv(t, "", `"ok":`+fakeCfg(`,"translation":"T"`)+`,"bad":`+fakeCfg(`,"error":"boom"`))
	r := e.run(t, "", false, "-s", "en", "x")
	if r.code != 0 {
		t.Errorf("partial: code %d", r.code)
	}
	bad := r.out.Translations[0]
	if bad.Service != "bad" || bad.Translation != nil || bad.Error == nil || *bad.Error != "boom" {
		t.Errorf("error entry: %+v", bad)
	}
	if !strings.Contains(r.stdout, `"translation":null`) {
		t.Errorf("stdout: %s", r.stdout)
	}

	e = newEnv(t, "", `"bad":`+fakeCfg(`,"error":"boom"`)+`,"worse":`+fakeCfg(`,"error":"bang"`))
	r = e.run(t, "", false, "-s", "en", "x")
	if r.code != 1 || len(r.out.Translations) != 2 {
		t.Errorf("total: code %d, %s", r.code, r.stdout)
	}
}

func TestTTYFormatting(t *testing.T) {
	e := defaultEnv(t)
	pretty := e.run(t, "", true, "-s", "en", "x")
	compact := e.run(t, "", false, "-s", "en", "x")
	if !strings.Contains(pretty.stdout, "\n  \"source_lang\"") {
		t.Errorf("tty output not indented: %q", pretty.stdout)
	}
	if strings.Count(compact.stdout, "\n") != 1 || !strings.HasSuffix(compact.stdout, "\n") {
		t.Errorf("non-tty output not one line: %q", compact.stdout)
	}
	if !reflect.DeepEqual(pretty.out, compact.out) {
		t.Errorf("content differs: %+v vs %+v", pretty.out, compact.out)
	}
}

func TestNoHTMLEscape(t *testing.T) {
	e := newEnv(t, "", `"a":`+fakeCfg(`,"translation":"a < b & c"`))
	r := e.run(t, "", false, "-s", "en", "a < b & c")
	if !strings.Contains(r.stdout, "a < b & c") || strings.Contains(r.stdout, string([]byte{'\\', 'u', '0', '0', '3', 'c'})) {
		t.Errorf("stdout: %s", r.stdout)
	}
}

func TestHistory(t *testing.T) {
	e := defaultEnv(t)
	r := e.run(t, "", false, "-s", "en", "hello")
	data, err := os.ReadFile(e.historyPath())
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) != 1 {
		t.Fatalf("history lines: %q", lines)
	}
	var h struct {
		Time  string `json:"time"`
		Query string `json:"query"`
		output
	}
	if err := json.Unmarshal([]byte(lines[0]), &h); err != nil {
		t.Fatal(err)
	}
	if h.Query != "hello" || h.Time == "" || !reflect.DeepEqual(h.output, r.out) {
		t.Errorf("history %+v, output %+v", h, r.out)
	}
}

func TestNoHistory(t *testing.T) {
	e := defaultEnv(t)
	e.run(t, "", false, "-s", "en", "--no-history", "x")
	if _, err := os.Stat(e.historyPath()); !os.IsNotExist(err) {
		t.Errorf("--no-history wrote history: %v", err)
	}
	e = newEnv(t, `,"history":false`, `"a":`+fakeCfg(`,"translation":"A"`))
	e.run(t, "", false, "-s", "en", "x")
	if _, err := os.Stat(e.historyPath()); !os.IsNotExist(err) {
		t.Errorf("history:false wrote history: %v", err)
	}
}

func TestHistoryUnwritable(t *testing.T) {
	e := defaultEnv(t)
	blocker := filepath.Join(e.dir, "blocker")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	e.vars["XDG_DATA_HOME"] = blocker
	r := e.run(t, "", false, "-s", "en", "x")
	if r.code != 0 || !strings.Contains(r.stderr, "warning") {
		t.Errorf("code %d, stderr %q", r.code, r.stderr)
	}
}

func TestDetectGerman(t *testing.T) {
	if testing.Short() {
		t.Skip("loads lingua models")
	}
	r := defaultEnv(t).run(t, "", false, "-t", "auto", "-s", "auto", "Hallo Welt, wie geht es dir?")
	if r.out.SourceLang != "de" || r.out.TargetLang != "zh-Hans" {
		t.Errorf("got %+v", r.out)
	}
}

func TestStream(t *testing.T) {
	e := newEnv(t, "", `"slow":`+fakeCfg(`,"translation":"S","delay":"100ms"`)+
		`,"llm":`+fakeCfg(`,"chunks":"Bon|jour"`)+
		`,"bad":`+fakeCfg(`,"error":"boom"`))
	r := e.run(t, "", true, "--stream", "-s", "en", "-t", "fr", "hello")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	lines := strings.Split(strings.TrimSuffix(r.stdout, "\n"), "\n")
	want := []string{
		`{"type":"start","source_lang":"en","target_lang":"fr","services":["bad","llm","slow"]}`,
		`{"type":"result","service":"bad","translation":null,"error":"boom"}`,
		`{"type":"delta","service":"llm","text":"Bon"}`,
		`{"type":"delta","service":"llm","text":"jour"}`,
		`{"type":"result","service":"llm","translation":"Bonjour","error":null}`,
		`{"type":"result","service":"slow","translation":"S","error":null}`,
	}
	if len(lines) != len(want) || lines[0] != want[0] || lines[5] != want[5] {
		t.Fatalf("stdout:\n%s", r.stdout)
	}
	// bad and llm finish at about the same time, so only llm's own order is fixed.
	var llm []string
	for _, l := range lines[1:5] {
		if l != want[1] {
			llm = append(llm, l)
		}
	}
	if !slices.Contains(lines, want[1]) || !reflect.DeepEqual(llm, want[2:5]) {
		t.Errorf("stdout:\n%s", r.stdout)
	}

	data, err := os.ReadFile(e.historyPath())
	if err != nil {
		t.Fatal(err)
	}
	var h output
	if err := json.Unmarshal(data, &h); err != nil {
		t.Fatal(err)
	}
	if got := serviceOrder(h); !reflect.DeepEqual(got, []string{"bad", "llm", "slow"}) || *h.Translations[1].Translation != "Bonjour" {
		t.Errorf("history: %s", data)
	}
}

func TestStreamAllFail(t *testing.T) {
	e := newEnv(t, "", `"bad":`+fakeCfg(`,"error":"boom"`))
	r := e.run(t, "", false, "--stream", "--no-history", "-s", "en", "x")
	if r.code != 1 || strings.Count(r.stdout, "\n") != 2 {
		t.Errorf("code %d, stdout %q", r.code, r.stdout)
	}
}
