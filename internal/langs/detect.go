package langs

import (
	"strings"
	"unicode"

	"github.com/pemistahl/lingua-go"
	"golang.org/x/text/language"
)

// Score is one language's confidence value.
type Score struct {
	Lang  lingua.Language
	Value float64
}

type scorer interface {
	Scores(text string) []Score // sorted descending
}

type linguaScorer struct{ d lingua.LanguageDetector }

func (s linguaScorer) Scores(text string) []Score {
	values := s.d.ComputeLanguageConfidenceValues(text)
	out := make([]Score, len(values))
	for i, v := range values {
		out[i] = Score{v.Language(), v.Value()}
	}
	return out
}

// Detector detects the source language in two passes, preferring the
// configured candidate languages.
type Detector struct {
	all        scorer // pass 1: all languages, low accuracy
	candidates scorer // pass 2: candidate languages, high accuracy
	list       []language.Tag
	threshold  float64
}

// NewDetector builds a detector for candidates (in priority order, already
// deduplicated by lingua language and all supported by lingua).
func NewDetector(candidates []language.Tag, outsideThreshold float64) *Detector {
	var ls []lingua.Language
	for _, t := range candidates {
		ls = append(ls, ToLingua(t))
	}
	d := &Detector{
		all:       linguaScorer{lingua.NewLanguageDetectorBuilder().FromAllLanguages().WithLowAccuracyMode().Build()},
		list:      candidates,
		threshold: outsideThreshold,
	}
	if len(ls) >= 2 { // FromLanguages panics on fewer
		d.candidates = linguaScorer{lingua.NewLanguageDetectorBuilder().FromLanguages(ls...).Build()}
	}
	return d
}

// Detect returns the language of text, or language.Und if it has no letters.
func (d *Detector) Detect(text string) language.Tag {
	scores := d.all.Scores(text)
	if len(scores) == 0 || scores[0].Value == 0 {
		return language.Und
	}
	top := scores[0]
	if d.index(top.Lang) < 0 && top.Value >= d.threshold {
		return d.kanji(text, FromLingua(top.Lang))
	}
	result := language.Und
	if d.candidates != nil {
		if s := d.candidates.Scores(text); len(s) > 0 {
			top = s[0]
		}
	}
	if i := d.index(top.Lang); i >= 0 {
		result = d.list[i]
	} else if len(d.list) > 0 {
		result = d.list[0]
	}
	return d.kanji(text, result)
}

// index returns the position of l in the candidate list, or -1.
func (d *Detector) index(l lingua.Language) int {
	for i, t := range d.list {
		if ToLingua(t) == l {
			return i
		}
	}
	return -1
}

// kanji resolves Han-only text detected as Chinese to Japanese when Japanese
// is preferred over Chinese in the candidate list.
func (d *Detector) kanji(text string, result language.Tag) language.Tag {
	if ToLingua(result) != lingua.Chinese || hasKana(text) {
		return result
	}
	ja, zh := d.index(lingua.Japanese), d.index(lingua.Chinese)
	if ja >= 0 && (zh < 0 || ja < zh) {
		return d.list[ja]
	}
	return result
}

func hasKana(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return unicode.In(r, unicode.Hiragana, unicode.Katakana)
	})
}
