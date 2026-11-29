package google

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/text/language"

	"xlate/internal/config"
)

type captured struct {
	method, path, key string
	body              map[string]any
}

// newServer echoes q back as the translation unless status/reply are set.
func newServer(t *testing.T, status int, reply string, got *captured) *Translator {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got.method, got.path, got.key = r.Method, r.URL.Path, r.URL.Query().Get("key")
		got.body = map[string]any{}
		_ = json.Unmarshal(b, &got.body)
		w.WriteHeader(status)
		if reply == "" {
			out, _ := json.Marshal(map[string]any{"data": map[string]any{"translations": []any{map[string]any{"translatedText": got.body["q"]}}}})
			w.Write(out)
			return
		}
		w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	svc, _ := New(config.ServiceConfig{Name: "google", Fields: map[string]string{"api_key": "test-key"}}, srv.Client())
	tr := svc.(*Translator)
	tr.base = srv.URL
	return tr
}

func TestRequest(t *testing.T) {
	var got captured
	tr := newServer(t, 200, "", &got)
	if _, err := tr.Translate(context.Background(), "hi", language.Und, language.MustParse("zh-Hans")); err != nil {
		t.Fatal(err)
	}
	if got.method != http.MethodPost || got.path != "/language/translate/v2" || got.key != "test-key" {
		t.Errorf("request: %+v", got)
	}
	if got.body["q"] != "hi" || got.body["target"] != "zh-CN" || got.body["format"] != "text" {
		t.Errorf("body: %v", got.body)
	}
	if _, ok := got.body["source"]; ok {
		t.Errorf("source sent for und: %v", got.body)
	}
	if _, err := tr.Translate(context.Background(), "hi", language.English, language.Japanese); err != nil {
		t.Fatal(err)
	}
	if got.body["source"] != "en" {
		t.Errorf("source: %v", got.body["source"])
	}
}

func TestMapLang(t *testing.T) {
	tests := map[string]string{
		"zh-Hans": "zh-CN", "zh-CN": "zh-CN", "zh": "zh-CN",
		"zh-Hant": "zh-TW", "zh-TW": "zh-TW", "zh-HK": "zh-TW",
		"pt": "pt-BR", "pt-BR": "pt-BR", "pt-PT": "pt-PT",
		"he": "he", "ja": "ja", "en-GB": "en",
	}
	for in, want := range tests {
		if got := mapLang(language.MustParse(in)); got != want {
			t.Errorf("mapLang(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestSuccessApostrophe(t *testing.T) {
	var got captured
	tr := newServer(t, 200, "", &got)
	out, err := tr.Translate(context.Background(), "it's", language.English, language.French)
	if err != nil || out != "it's" {
		t.Errorf("got %q, %v", out, err)
	}
}

func TestErrors(t *testing.T) {
	tests := []struct {
		status      int
		reply, want string
	}{
		{400, `{"error":{"code":400,"message":"API key not valid. Please pass a valid API key.","status":"INVALID_ARGUMENT"}}`, "HTTP 400: API key not valid. Please pass a valid API key."},
		{200, `{"data":{"translations":[]}}`, "no translations in response"},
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
