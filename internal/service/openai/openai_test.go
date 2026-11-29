package openai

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

func TestRenderPrompt(t *testing.T) {
	zh := language.MustParse("zh-Hans")
	if got := renderPrompt(DefaultPrompt, language.English, zh); !strings.Contains(got, "from English to Simplified Chinese") {
		t.Errorf("default: %q", got)
	}
	if got := renderPrompt(DefaultPrompt, language.Und, zh); !strings.Contains(got, "from the detected language to Simplified Chinese") {
		t.Errorf("und: %q", got)
	}
	if got := renderPrompt("{source_lang}->{target_lang}", language.Japanese, language.French); got != "Japanese->French" {
		t.Errorf("custom: %q", got)
	}
}

type captured struct {
	path, auth string
	body       map[string]any
}

const okReply = `{"choices":[{"index":0,"message":{"role":"assistant","content":"  你好\n"},"finish_reason":"stop"}]}`

func newServer(t *testing.T, fields map[string]string, temp *float64, status int, reply string, got *captured) *Translator {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got.path, got.auth = r.URL.Path, r.Header.Get("Authorization")
		got.body = map[string]any{}
		_ = json.Unmarshal(b, &got.body)
		w.WriteHeader(status)
		w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	f := map[string]string{"model": "m"}
	for k, v := range fields {
		f[k] = v
	}
	f["base_url"] = srv.URL + f["base_url"]
	svc, _ := New(config.ServiceConfig{Name: "llm", Fields: f, Temperature: temp}, srv.Client())
	return svc.(*Translator)
}

func TestRequest(t *testing.T) {
	zero, warm := 0.0, 0.3
	tests := []struct {
		name     string
		fields   map[string]string
		temp     *float64
		wantPath string
		wantAuth string
		wantTemp any // nil means absent
	}{
		{"no slash, no key", map[string]string{"base_url": "/v1"}, &zero, "/v1/chat/completions", "", 0.0},
		{"slash, key", map[string]string{"base_url": "/v1/", "api_key": "test-key"}, &warm, "/v1/chat/completions", "Bearer test-key", 0.3},
		{"temperature null", map[string]string{"base_url": "/v1"}, nil, "/v1/chat/completions", "", nil},
	}
	for _, tt := range tests {
		var got captured
		tr := newServer(t, tt.fields, tt.temp, 200, okReply, &got)
		out, err := tr.Translate(context.Background(), "hello", language.English, language.MustParse("zh-Hans"))
		if err != nil || out != "  你好\n" {
			t.Errorf("%s: got %q, %v", tt.name, out, err)
		}
		if got.path != tt.wantPath || got.auth != tt.wantAuth {
			t.Errorf("%s: path %q auth %q", tt.name, got.path, got.auth)
		}
		temp, ok := got.body["temperature"]
		if (tt.wantTemp == nil && ok) || (tt.wantTemp != nil && temp != tt.wantTemp) {
			t.Errorf("%s: temperature %v (present %v), want %v", tt.name, temp, ok, tt.wantTemp)
		}
		if got.body["stream"] != false || got.body["model"] != "m" {
			t.Errorf("%s: body %v", tt.name, got.body)
		}
		msgs, _ := got.body["messages"].([]any)
		if len(msgs) != 2 {
			t.Fatalf("%s: messages %v", tt.name, got.body["messages"])
		}
		sys, user := msgs[0].(map[string]any), msgs[1].(map[string]any)
		if sys["role"] != "system" || user["role"] != "user" || user["content"] != "hello" {
			t.Errorf("%s: messages %v", tt.name, msgs)
		}
	}
}

func TestErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		reply  string
		want   string
	}{
		{"openai", 404, `{"error":{"message":"bad model","type":"invalid_request_error","code":"model_not_found"}}`, "HTTP 404: bad model"},
		{"openrouter", 401, `{"error":{"code":401,"message":"No auth"}}`, "HTTP 401: No auth"},
		{"no choices", 200, `{"choices":[]}`, "no choices in response"},
		{"null content", 200, `{"choices":[{"message":{"role":"assistant","content":null}}]}`, "empty content in response"},
		{"empty content", 200, `{"choices":[{"message":{"role":"assistant","content":""}}]}`, "empty content in response"},
	}
	for _, tt := range tests {
		var got captured
		tr := newServer(t, map[string]string{"base_url": "/v1"}, nil, tt.status, tt.reply, &got)
		_, err := tr.Translate(context.Background(), "hello", language.English, language.Japanese)
		if err == nil || err.Error() != tt.want {
			t.Errorf("%s: got %v, want %q", tt.name, err, tt.want)
		}
	}
}
