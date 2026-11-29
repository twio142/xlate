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
	none := Score{} // marks pass 2 as not expected to be called
	tests := []struct {
		name         string
		pass1, pass2 Score
		list         []language.Tag
		text, want   string
	}{
		{"no letters", Score{lingua.Chinese, 0}, none, tags("zh-Hans", "en"), "12345", "und"},
		{"outside confident", Score{lingua.German, 0.96}, none, tags("zh-Hans", "en"), "Hallo Welt", "de"},
		{"outside below threshold", Score{lingua.German, 0.49}, Score{lingua.English, 0.7}, tags("zh-Hans", "en"), "x", "en"},
		{"threshold inclusive", Score{lingua.German, 0.50}, none, tags("zh-Hans", "en"), "x", "de"},
		{"in list goes to pass 2", Score{lingua.English, 0.70}, Score{lingua.English, 0.8}, tags("zh-Hans", "en"), "x", "en"},
		{"noisy word", Score{lingua.Sotho, 0.25}, Score{lingua.English, 0.7}, tags("zh-Hans", "en"), "hello", "en"},
		{"kanji, Chinese first", Score{lingua.Chinese, 1}, Score{lingua.Chinese, 1}, tags("zh-Hans", "en", "ja"), "東京大学", "zh-Hans"},
		{"kanji, Japanese first", Score{lingua.Chinese, 1}, Score{lingua.Chinese, 1}, tags("ja", "en", "zh-Hans"), "東京大学", "ja"},
		{"kanji, Chinese absent", Score{lingua.Chinese, 1}, none, tags("en", "ja"), "東京大学", "ja"},
		{"kanji, Japanese absent", Score{lingua.Chinese, 1}, none, tags("en", "fr"), "東京大学", "zh"},
		{"kana present", Score{lingua.Chinese, 1}, Score{lingua.Chinese, 1}, tags("ja", "en", "zh-Hans"), "東京で食べる", "zh-Hans"},
		{"subtag kept", Score{lingua.Chinese, 1}, Score{lingua.Chinese, 1}, tags("zh-Hant", "en"), "這是繁體中文", "zh-Hant"},
	}
	for _, tt := range tests {
		p1, p2 := &fakeScorer{top: tt.pass1}, &fakeScorer{top: tt.pass2}
		d := &Detector{all: p1, candidates: p2, list: tt.list, threshold: 0.5}
		if got := d.Detect(tt.text).String(); got != tt.want {
			t.Errorf("%s: got %s, want %s", tt.name, got, tt.want)
		}
		if tt.pass2 == none && p2.calls != 0 {
			t.Errorf("%s: pass 2 called %d times, want 0", tt.name, p2.calls)
		}
		if tt.pass2 != none && p2.calls != 1 {
			t.Errorf("%s: pass 2 called %d times, want 1", tt.name, p2.calls)
		}
	}
}
