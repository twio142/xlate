package langs

import "testing"

func TestDetectLingua(t *testing.T) {
	if testing.Short() {
		t.Skip("loads lingua models")
	}
	d := NewDetector(tags("zh-Hans", "en", "ja", "fr"), 0.5)
	tests := []struct{ text, want string }{
		{"Hallo Welt, wie geht es dir?", "de"},
		{"The quick brown fox jumps over the lazy dog", "en"},
		{"Cabinet of Infographic Curiosities", "en"},
		{"Gallia est omnis divisa in partes tres", "la"},
		{"hello", "en"},
		{"chat", "en"},
		{"bonjour", "fr"},
		{"你好", "zh-Hans"},
		{"這是繁體中文", "zh-Hans"},
		{"食べる", "ja"},
		{"東京大学に行く", "ja"},
		{"東京大学", "zh-Hans"},
		{"12345", "und"},
		{"!!!", "und"},
		{"🙂", "und"},
	}
	for _, tt := range tests {
		if got := d.Detect(tt.text).String(); got != tt.want {
			t.Errorf("Detect(%q) = %s, want %s", tt.text, got, tt.want)
		}
	}
}
