package langs

import (
	"testing"

	"github.com/pemistahl/lingua-go"
	"golang.org/x/text/language"
)

func TestParseLang(t *testing.T) {
	tests := []struct {
		in      string
		want    string
		auto    bool
		wantErr bool
	}{
		{in: "auto", auto: true},
		{in: "AUTO", auto: true},
		{in: " Auto ", auto: true},
		{in: "EN-us", want: "en-US"},
		{in: "iw", want: "he"},
		{in: "zh-hans", want: "zh-Hans"},
		{in: "not a tag!", wantErr: true},
	}
	for _, tt := range tests {
		tag, auto, err := ParseLang(tt.in)
		if tt.wantErr {
			if err == nil {
				t.Errorf("ParseLang(%q): want error, got %v", tt.in, tag)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseLang(%q): %v", tt.in, err)
			continue
		}
		if auto != tt.auto {
			t.Errorf("ParseLang(%q) auto = %v, want %v", tt.in, auto, tt.auto)
		}
		if !tt.auto && tag.String() != tt.want {
			t.Errorf("ParseLang(%q) = %s, want %s", tt.in, tag, tt.want)
		}
	}
}

func TestSameBase(t *testing.T) {
	tests := []struct {
		a, b language.Tag
		want bool
	}{
		{language.MustParse("zh-Hans"), language.MustParse("zh-Hant"), true},
		{language.MustParse("zh-Hans"), language.MustParse("zh-TW"), true},
		{language.English, language.MustParse("en-GB"), true},
		{language.English, language.French, false},
		{language.Und, language.English, false},
		{language.English, language.Und, false},
	}
	for _, tt := range tests {
		if got := SameBase(tt.a, tt.b); got != tt.want {
			t.Errorf("SameBase(%s, %s) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestToLingua(t *testing.T) {
	tests := []struct {
		in   string
		want lingua.Language
	}{
		{"en", lingua.English},
		{"zh-Hans", lingua.Chinese},
		{"ja", lingua.Japanese},
		{"nb", lingua.Bokmal},
		{"tl", lingua.Tagalog},
		// x/text parses "tl" as "fil", so both must map to Tagalog.
		{"fil", lingua.Tagalog},
		{"no", lingua.Unknown},
		{"yue", lingua.Unknown},
	}
	for _, tt := range tests {
		if got := ToLingua(language.MustParse(tt.in)); got != tt.want {
			t.Errorf("ToLingua(%s) = %v, want %v", tt.in, got, tt.want)
		}
	}
	if got := ToLingua(language.Und); got != lingua.Unknown {
		t.Errorf("ToLingua(und) = %v, want Unknown", got)
	}
}

func TestFromLingua(t *testing.T) {
	tests := []struct {
		in   lingua.Language
		want string
	}{
		{lingua.German, "de"},
		{lingua.Japanese, "ja"},
	}
	for _, tt := range tests {
		if got := FromLingua(tt.in).String(); got != tt.want {
			t.Errorf("FromLingua(%v) = %s, want %s", tt.in, got, tt.want)
		}
	}
}

func TestEnglishName(t *testing.T) {
	tests := []struct {
		in   language.Tag
		want string
	}{
		{language.MustParse("pt-BR"), "Brazilian Portuguese"},
		{language.MustParse("zh-Hant"), "Traditional Chinese"},
		{language.Japanese, "Japanese"},
		{language.Und, "the detected language"},
	}
	for _, tt := range tests {
		if got := EnglishName(tt.in); got != tt.want {
			t.Errorf("EnglishName(%s) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
