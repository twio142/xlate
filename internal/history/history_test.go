package history

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"xlate/internal/service"
)

func entry(query string) Entry {
	tr := "你好"
	return Entry{
		Time:         time.Date(2026, 11, 29, 10, 15, 30, 0, time.Local),
		Query:        query,
		SourceLang:   "en",
		TargetLang:   "zh-Hans",
		Translations: []service.Result{{Service: "deepl", Translation: &tr}},
	}
}

func readLines(t *testing.T, path string) []Entry {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []Entry
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e Entry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatalf("line %q: %v", sc.Text(), err)
		}
		out = append(out, e)
	}
	return out
}

func TestAppendCreatesWithModes(t *testing.T) {
	old := syscall.Umask(0)
	defer syscall.Umask(old)
	dir := filepath.Join(t.TempDir(), "xlate")
	path := filepath.Join(dir, "history.jsonl")
	if err := Append(path, entry("hello")); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("dir mode %v, %v", fi.Mode().Perm(), err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v, %v", fi.Mode().Perm(), err)
	}
}

func TestAppendTwoLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	for _, q := range []string{"one", "two"} {
		if err := Append(path, entry(q)); err != nil {
			t.Fatal(err)
		}
	}
	lines := readLines(t, path)
	if len(lines) != 2 || lines[0].Query != "one" || lines[1].Query != "two" {
		t.Fatalf("lines: %+v", lines)
	}
	want := entry("one")
	got := lines[0]
	if !got.Time.Equal(want.Time) || got.SourceLang != "en" || got.TargetLang != "zh-Hans" ||
		len(got.Translations) != 1 || *got.Translations[0].Translation != "你好" || got.Translations[0].Error != nil {
		t.Errorf("entry: %+v", got)
	}
	raw, _ := os.ReadFile(path)
	if first := strings.SplitN(string(raw), "\n", 2)[0]; !strings.HasPrefix(first, `{"time":"2026-11-29T10:15:30`) || !strings.Contains(first, `"error":null`) {
		t.Errorf("line format: %s", first)
	}
}

func TestAppendKeepsExistingMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Append(path, entry("x")); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o644 {
		t.Errorf("mode changed to %v", fi.Mode().Perm())
	}
}

func TestAppendConcurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			if err := Append(path, entry(fmt.Sprintf("q%d", i))); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	lines := readLines(t, path)
	if len(lines) != 50 {
		t.Fatalf("%d lines", len(lines))
	}
	seen := map[string]int{}
	for _, e := range lines {
		seen[e.Query]++
	}
	for i := range 50 {
		if q := fmt.Sprintf("q%d", i); seen[q] != 1 {
			t.Errorf("%s seen %d times", q, seen[q])
		}
	}
}

func TestAppendFailure(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Append(filepath.Join(file, "history.jsonl"), entry("x")); err == nil {
		t.Error("want error when parent is a regular file")
	}
}

func TestDefaultPath(t *testing.T) {
	for _, v := range []string{"", "relative"} {
		env := map[string]string{"HOME": "/home/u", "XDG_DATA_HOME": v}
		got := DefaultPath(func(k string) string { return env[k] })
		if want := "/home/u/.local/share/xlate/history.jsonl"; got != want {
			t.Errorf("XDG_DATA_HOME=%q: got %q, want %q", v, got, want)
		}
	}
	got := DefaultPath(func(k string) string { return map[string]string{"HOME": "/home/u"}[k] })
	if want := "/home/u/.local/share/xlate/history.jsonl"; got != want {
		t.Errorf("unset: got %q", got)
	}
}
