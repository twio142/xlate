package deepl

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/text/language"

	"xlate/internal/config"
)

type captured struct {
	auth, rawQuery, rawBody, path string
	body                          map[string]any
}

func newServer(t *testing.T, status int, reply string, got *captured) *Translator {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got.auth, got.rawQuery, got.rawBody, got.path = r.Header.Get("Authorization"), r.URL.RawQuery, string(b), r.URL.Path
		got.body = map[string]any{}
		_ = json.Unmarshal(b, &got.body)
		w.WriteHeader(status)
		w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	svc, _ := New(config.ServiceConfig{Name: "deepl", Fields: map[string]string{"api_key": "test-key:fx"}}, srv.Client())
	tr := svc.(*Translator)
	tr.base = srv.URL
	return tr
}

func TestBaseURL(t *testing.T) {
	if got := baseURL("abc:fx"); got != freeBase {
		t.Errorf("free: %s", got)
	}
	if got := baseURL("abc"); got != proBase {
		t.Errorf("pro: %s", got)
	}
}

func TestRequest(t *testing.T) {
	var got captured
	tr := newServer(t, 200, `{"translations":[{"detected_source_language":"EN","text":"你好"}]}`, &got)
	out, err := tr.Translate(context.Background(), "hello", language.Und, language.MustParse("zh-Hans"))
	if err != nil || out != "你好" {
		t.Fatalf("got %q, %v", out, err)
	}
	if got.path != "/v2/translate" || got.auth != "DeepL-Auth-Key test-key:fx" {
		t.Errorf("path %q, auth %q", got.path, got.auth)
	}
	if strings.Contains(got.rawQuery+got.rawBody, "auth_key") {
		t.Errorf("auth_key sent: %q %q", got.rawQuery, got.rawBody)
	}
	text, ok := got.body["text"].([]any)
	if !ok || len(text) != 1 || text[0] != "hello" {
		t.Errorf("text: %v", got.body["text"])
	}
	if got.body["target_lang"] != "ZH-HANS" {
		t.Errorf("target_lang: %v", got.body["target_lang"])
	}
	if _, ok := got.body["source_lang"]; ok {
		t.Errorf("source_lang sent for und")
	}
	if _, err := tr.Translate(context.Background(), "hello", language.English, language.Japanese); err != nil {
		t.Fatal(err)
	}
	if got.body["source_lang"] != "EN" {
		t.Errorf("source_lang: %v", got.body["source_lang"])
	}
}

func TestMapping(t *testing.T) {
	source := map[string]string{"en": "EN", "en-GB": "EN", "zh-Hans": "ZH", "zh-Hant": "ZH", "pt-BR": "PT", "pt-PT": "PT", "ja": "JA"}
	for in, want := range source {
		if got := sourceLang(language.MustParse(in)); got != want {
			t.Errorf("sourceLang(%s) = %s, want %s", in, got, want)
		}
	}
	target := map[string]string{
		"en": "EN-US", "en-GB": "EN-GB", "zh-Hans": "ZH-HANS", "zh-Hant": "ZH-HANT",
		"zh-CN": "ZH-HANS", "zh-TW": "ZH-HANT", "pt": "PT-BR", "pt-BR": "PT-BR", "pt-PT": "PT-PT", "ja": "JA",
	}
	for in, want := range target {
		if got := targetLang(language.MustParse(in)); got != want {
			t.Errorf("targetLang(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestErrors(t *testing.T) {
	tests := []struct {
		status      int
		reply, want string
	}{
		{403, `{"message":"Forbidden"}`, "HTTP 403: Forbidden"},
		{456, `{"message":"Quota exceeded"}`, "HTTP 456: Quota exceeded"},
		{429, ``, "HTTP 429: Too Many Requests"},
		{200, `{"translations":[]}`, "no translations in response"},
	}
	for _, tt := range tests {
		var got captured
		tr := newServer(t, tt.status, tt.reply, &got)
		_, err := tr.Translate(context.Background(), "hi", language.English, language.French)
		if err == nil || err.Error() != tt.want {
			t.Errorf("got %v, want %q", err, tt.want)
		}
	}
}
