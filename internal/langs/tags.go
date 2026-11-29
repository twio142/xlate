// Package langs holds language tag helpers, target selection and detection.
package langs

import (
	"strings"

	"github.com/pemistahl/lingua-go"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

// ParseLang parses a language flag or config value. "auto" (any case) is
// reported with auto set to true, since language.Parse rejects it.
func ParseLang(s string) (tag language.Tag, auto bool, err error) {
	s = strings.TrimSpace(s)
	if strings.EqualFold(s, "auto") {
		return language.Und, true, nil
	}
	tag, err = language.Parse(s)
	if err != nil {
		return language.Und, false, err
	}
	return tag, false, nil
}

// SameBase reports whether a and b share a base language. Und never matches,
// because language.Und.Base() infers "en".
func SameBase(a, b language.Tag) bool {
	if a == language.Und || b == language.Und {
		return false
	}
	ba, _ := a.Base()
	bb, _ := b.Base()
	return ba == bb
}

// ToLingua maps a tag's base language to lingua, or lingua.Unknown.
func ToLingua(t language.Tag) lingua.Language {
	if t == language.Und {
		return lingua.Unknown
	}
	base, _ := t.Base()
	// x/text canonicalizes "tl" to "fil", so Filipino stands for Tagalog.
	if base.String() == "fil" {
		return lingua.Tagalog
	}
	iso := lingua.GetIsoCode639_1FromValue(base.String())
	if iso == lingua.UnknownIsoCode639_1 {
		return lingua.Unknown
	}
	return lingua.GetLanguageFromIsoCode639_1(iso)
}

// FromLingua returns the language's ISO 639-1 code as a tag.
func FromLingua(l lingua.Language) language.Tag {
	if l == lingua.Unknown {
		return language.Und
	}
	t, err := language.Parse(strings.ToLower(l.IsoCode639_1().String()))
	if err != nil {
		return language.Und
	}
	return t
}

// EnglishName returns the English name of t for use in LLM prompts.
func EnglishName(t language.Tag) string {
	if t == language.Und {
		return "the detected language"
	}
	return display.English.Tags().Name(t)
}
