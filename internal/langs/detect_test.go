package langs

import (
	"testing"

	"github.com/pemistahl/lingua-go"
	"golang.org/x/text/language"
)

type fakeScorer struct {
	top   Score
	calls int
}

func (f *fakeScorer) Scores(string) []Score {
	f.calls++
	return []Score{f.top, {lingua.Yoruba, 0}}
}

func tags(ss ...string) []language.Tag {
	var out []language.Tag
	for _, s := range ss {
		out = append(out, language.MustParse(s))
	}
	return out
}

func TestDetectDecision(t *testing.T) {
	tests := []struct {
		name         string
		pass1, pass2 Score
		nominate     bool
		list         []language.Tag
		text, want   string
	}{
		{"no letters", Score{lingua.Chinese, 0}, Score{}, false, tags("zh-Hans", "en"), "12345", "und"},
		{"outside confident", Score{lingua.German, 0.96}, Score{lingua.German, 0.9}, true, tags("zh-Hans", "en"), "Hallo Welt", "de"},
		{"outside overruled", Score{lingua.Latin, 0.79}, Score{lingua.English, 0.49}, true, tags("zh-Hans", "en"), "Cabinet of Curiosities", "en"},
		{"outside below threshold", Score{lingua.German, 0.49}, Score{lingua.English, 0.7}, false, tags("zh-Hans", "en"), "x", "en"},
		{"threshold inclusive", Score{lingua.German, 0.50}, Score{lingua.German, 0.6}, true, tags("zh-Hans", "en"), "x", "de"},
		{"in list goes to pass 2", Score{lingua.English, 0.70}, Score{lingua.English, 0.8}, false, tags("zh-Hans", "en"), "x", "en"},
		{"noisy word", Score{lingua.Sotho, 0.25}, Score{lingua.English, 0.7}, false, tags("zh-Hans", "en"), "hello", "en"},
		{"kanji, Chinese first", Score{lingua.Chinese, 1}, Score{lingua.Chinese, 1}, false, tags("zh-Hans", "en", "ja"), "東京大学", "zh-Hans"},
		{"kanji, Japanese first", Score{lingua.Chinese, 1}, Score{lingua.Chinese, 1}, false, tags("ja", "en", "zh-Hans"), "東京大学", "ja"},
		{"kanji, Chinese absent", Score{lingua.Chinese, 1}, Score{lingua.Chinese, 1}, true, tags("en", "ja"), "東京大学", "ja"},
		{"kanji, Japanese absent", Score{lingua.Chinese, 1}, Score{lingua.Chinese, 1}, true, tags("en", "fr"), "東京大学", "zh"},
		{"kana present", Score{lingua.Chinese, 1}, Score{lingua.Chinese, 1}, false, tags("ja", "en", "zh-Hans"), "東京で食べる", "zh-Hans"},
		{"subtag kept", Score{lingua.Chinese, 1}, Score{lingua.Chinese, 1}, false, tags("zh-Hant", "en"), "這是繁體中文", "zh-Hant"},
	}
	for _, tt := range tests {
		p2 := &fakeScorer{top: tt.pass2}
		var nominated []lingua.Language
		d := &Detector{all: &fakeScorer{top: tt.pass1}, list: tt.list, threshold: 0.5}
		d.pass2 = func(n []lingua.Language) scorer { nominated = n; return p2 }
		if got := d.Detect(tt.text).String(); got != tt.want {
			t.Errorf("%s: got %s, want %s", tt.name, got, tt.want)
		}
		wantCalls := 1
		if tt.want == "und" {
			wantCalls = 0
		}
		if p2.calls != wantCalls {
			t.Errorf("%s: pass 2 called %d times, want %d", tt.name, p2.calls, wantCalls)
		}
		if tt.nominate != (len(nominated) == 1 && nominated[0] == tt.pass1.Lang) {
			t.Errorf("%s: nominated %v, want nominate=%v", tt.name, nominated, tt.nominate)
		}
	}
}
