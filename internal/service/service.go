// Package service defines the translation service interface, the adapter
// registry and the concurrent runner.
package service

import (
	"context"

	"golang.org/x/text/language"
)

// Service translates text with one backend.
type Service interface {
	Name() string
	// source may be language.Und for auto-detect.
	Translate(ctx context.Context, text string, source, target language.Tag) (string, error)
}

// Streamer is implemented by services that can report partial output.
type Streamer interface {
	// TranslateStream calls emit with each new chunk, in order, from the
	// calling goroutine, and returns the full translation.
	TranslateStream(ctx context.Context, text string, source, target language.Tag, emit func(chunk string)) (string, error)
}

// Result is one service's outcome. Exactly one of Translation and Error is
// non-nil; nil encodes as JSON null.
type Result struct {
	Service     string  `json:"service"`
	Translation *string `json:"translation"`
	Error       *string `json:"error"`
}
