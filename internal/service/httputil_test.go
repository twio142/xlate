package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func extractMessage(body []byte) string {
	var e struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(body, &e)
	return e.Message
}

func TestDoJSON(t *testing.T) {
	html := "<html>" + strings.Repeat("x", 300) + "</html>"
	tests := []struct {
		name    string
		status  int
		body    string
		want    string // decoded value on success
		wantErr string // substring of the error
	}{
		{name: "ok", status: 200, body: `{"value":"hi"}`, want: "hi"},
		{name: "extractor", status: 400, body: `{"message":"bad input"}`, wantErr: "HTTP 400: bad input"},
		{name: "html", status: 502, body: html, wantErr: "HTTP 502: " + html[:200]},
		{name: "empty body", status: 429, body: "", wantErr: "HTTP 429: Too Many Requests"},
		{name: "invalid json", status: 200, body: `{"value":`, wantErr: "decoding response"},
	}
	for _, tt := range tests {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tt.status)
			w.Write([]byte(tt.body))
		}))
		req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
		var out struct {
			Value string `json:"value"`
		}
		err := DoJSON(context.Background(), srv.Client(), req, &out, extractMessage)
		srv.Close()
		if tt.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("%s: want error %q, got %v", tt.name, tt.wantErr, err)
			}
			if tt.name == "html" && err != nil && err.Error() != tt.wantErr {
				t.Errorf("%s: body not truncated: %d bytes", tt.name, len(err.Error()))
			}
			continue
		}
		if err != nil || out.Value != tt.want {
			t.Errorf("%s: got %q, %v", tt.name, out.Value, err)
		}
	}
}

func TestDoJSONCancelled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	var out struct{}
	if err := DoJSON(ctx, srv.Client(), req, &out, nil); err == nil {
		t.Error("want error for cancelled context")
	}
}
