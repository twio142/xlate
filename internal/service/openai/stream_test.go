package openai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"

	"golang.org/x/text/language"

	"xlate/internal/config"
)

func sse(chunks ...string) string {
	var b strings.Builder
	for _, c := range chunks {
		b.WriteString("data: " + c + "\n\n")
	}
	return b.String()
}

func delta(s string) string {
	b, _ := json.Marshal(s)
	return `{"choices":[{"index":0,"delta":{"content":` + string(b) + `},"finish_reason":null}]}`
}

const stop = `{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`

func TestReadStream(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		chunks  []string
		want    string
		wantErr string
	}{
		{"basic", sse(`{"choices":[{"delta":{"role":"assistant","content":""}}]}`, delta("你"), delta("好"), stop, "[DONE]"), []string{"你", "好"}, "你好", ""},
		{"crlf and comments", ": OPENROUTER PROCESSING\r\n\r\nevent: message\r\nid: 1\r\ndata:" + delta("a") + "\r\n\r\ndata: [DONE]\r\n\r\n", []string{"a"}, "a", ""},
		{"multi-line data", "data: {\"choices\":[{\"delta\":\ndata: {\"content\":\"x\"}}]}\n\ndata: [DONE]\n\n", []string{"x"}, "x", ""},
		{"usage chunk", sse(delta("x"), `{"choices":[],"usage":{"total_tokens":3}}`, "[DONE]"), []string{"x"}, "x", ""},
		{"no trailing blank line", sse(delta("x")) + "data: [DONE]", []string{"x"}, "x", ""},
		{"stops at DONE", sse(delta("x"), "[DONE]", delta("y")), []string{"x"}, "x", ""},
		{"finish without DONE", sse(delta("x"), stop), []string{"x"}, "x", ""},
		{"truncated", sse(delta("x")), []string{"x"}, "", "stream ended unexpectedly"},
		{"mid-stream error", sse(delta("x"), `{"error":{"code":502,"message":"Provider disconnected"},"choices":[{"delta":{"content":""},"finish_reason":"error"}]}`), []string{"x"}, "", "Provider disconnected"},
		{"error without message", sse(`{"error":{}}`), nil, "", "stream error"},
		{"bad json", sse("{nope"), nil, "", "decoding stream chunk: invalid character 'n' looking for beginning of object key string"},
		{"empty", sse(delta(" \n"), stop, "[DONE]"), []string{" \n"}, "", "empty content in response"},
	}
	for _, tt := range tests {
		var chunks []string
		got, err := readStream(iotest.OneByteReader(strings.NewReader(tt.body)), func(s string) { chunks = append(chunks, s) })
		if tt.wantErr != "" {
			if err == nil || err.Error() != tt.wantErr {
				t.Errorf("%s: got error %v, want %q", tt.name, err, tt.wantErr)
			}
		} else if err != nil || got != tt.want {
			t.Errorf("%s: got %q, %v; want %q", tt.name, got, err, tt.want)
		}
		if !reflect.DeepEqual(chunks, tt.chunks) {
			t.Errorf("%s: chunks %q, want %q", tt.name, chunks, tt.chunks)
		}
	}
}

func TestReadStreamLongLine(t *testing.T) {
	long := strings.Repeat("x", 512<<10)
	got, err := readStream(strings.NewReader(sse(delta(long), "[DONE]")), func(string) {})
	if err != nil || got != long {
		t.Errorf("got %d bytes, %v", len(got), err)
	}
}

func streamServer(t *testing.T, status int, contentType string, parts ...string) (*Translator, *captured) {
	t.Helper()
	got := &captured{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got.path, got.auth = r.URL.Path, r.Header.Get("Accept")
		got.body = map[string]any{}
		_ = json.Unmarshal(b, &got.body)
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		for _, p := range parts {
			w.Write([]byte(p))
			w.(http.Flusher).Flush()
		}
	}))
	t.Cleanup(srv.Close)
	svc, _ := New(config.ServiceConfig{Name: "llm", Fields: map[string]string{"model": "m", "base_url": srv.URL + "/v1"}}, srv.Client())
	return svc.(*Translator), got
}

func TestTranslateStream(t *testing.T) {
	body := sse(delta("Bon"), delta("jour"), stop, "[DONE]")
	tr, got := streamServer(t, 200, "text/event-stream; charset=utf-8", body[:10], body[10:30], body[30:])
	var chunks []string
	out, err := tr.TranslateStream(context.Background(), "hello", language.English, language.French, func(s string) { chunks = append(chunks, s) })
	if err != nil || out != "Bonjour" || !reflect.DeepEqual(chunks, []string{"Bon", "jour"}) {
		t.Errorf("got %q, %v, chunks %q", out, err, chunks)
	}
	if got.body["stream"] != true || got.auth != "text/event-stream" || got.path != "/v1/chat/completions" {
		t.Errorf("request: %+v", got)
	}
}

func TestTranslateStreamFallback(t *testing.T) {
	tr, _ := streamServer(t, 200, "application/json", okReply)
	called := false
	out, err := tr.TranslateStream(context.Background(), "hello", language.English, language.Chinese, func(string) { called = true })
	if err != nil || out != "  你好\n" || called {
		t.Errorf("got %q, %v, emit called %v", out, err, called)
	}
}

func TestTranslateStreamHTTPError(t *testing.T) {
	tr, _ := streamServer(t, 429, "application/json", `{"error":{"message":"slow down"}}`)
	_, err := tr.TranslateStream(context.Background(), "hello", language.English, language.Chinese, func(string) {})
	if err == nil || err.Error() != "HTTP 429: slow down" {
		t.Errorf("got %v", err)
	}
}
