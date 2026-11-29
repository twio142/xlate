package langs

import (
	"testing"

	"golang.org/x/text/language"
)

func TestSelectTarget(t *testing.T) {
	zhHans := language.MustParse("zh-Hans")
	tests := []struct {
		source, primary, secondary language.Tag
		want                       language.Tag
	}{
		{zhHans, zhHans, language.English, language.English},
		{language.MustParse("zh-Hant"), zhHans, language.English, language.English},
		{language.English, zhHans, language.English, zhHans},
		{language.German, zhHans, language.English, zhHans},
		{language.Und, zhHans, language.English, zhHans},
		{language.Und, language.English, zhHans, language.English},
	}
	for _, tt := range tests {
		got := SelectTarget(tt.source, tt.primary, tt.secondary)
		if got != tt.want {
			t.Errorf("SelectTarget(%s, %s, %s) = %s, want %s", tt.source, tt.primary, tt.secondary, got, tt.want)
		}
	}
}
