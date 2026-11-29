// Package history appends invocations to a JSON Lines file.
package history

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"xlate/internal/config"
	"xlate/internal/service"
)

// Entry is one history line.
type Entry struct {
	Time         time.Time        `json:"time"`
	Query        string           `json:"query"`
	SourceLang   string           `json:"source_lang"`
	TargetLang   string           `json:"target_lang"`
	Translations []service.Result `json:"translations"`
}

// MarshalJSON encodes Time as RFC 3339 in local time, without fractions.
func (e Entry) MarshalJSON() ([]byte, error) {
	type plain Entry
	return json.Marshal(struct {
		Time string `json:"time"`
		plain
	}{e.Time.Local().Format(time.RFC3339), plain(e)})
}

// DefaultPath is the default history file location.
func DefaultPath(getenv func(string) string) string {
	return filepath.Join(config.XDGDir(getenv, "XDG_DATA_HOME", ".local/share"), "xlate", "history.jsonl")
}

// Append writes e as one line to path with a single Write call.
func Append(path string, e Entry) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(line, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}
