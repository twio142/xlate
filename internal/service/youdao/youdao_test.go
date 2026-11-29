package youdao

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/language"

	"xlate/internal/config"
)

const (
	appKey    = "app-id-123"
	appSecret = "secret-xyz"
	testSalt  = "salt-1"
	curtime   = "1700000000"
)

func TestSignInput(t *testing.T) {
	tests := []struct{ q, want string }{
		{strings.Repeat("a", 20), strings.Repeat("a", 20)},
		{"abcdefghij" + "X" + "klmnopqrst", "abcdefghij21klmnopqrst"},
		{strings.Repeat("🙂", 21), strings.Repeat("🙂", 10) + "21" + strings.Repeat("🙂", 10)},
		{"The quick brown fox jumps over the lazy dog", "The quick 43e lazy dog"},
		{"今天天气很好我们一起去公园散步吧然后回家吃饭", "今天天气很好我们一起22园散步吧然后回家吃饭"},
	}
	for _, tt := range tests {
		if got := signInput(tt.q); got != tt.want {
			t.Errorf("signInput(%q) = %q, want %q", tt.q, got, tt.want)
		}
	}
}

func TestSign(t *testing.T) {
	tests := []struct{ q, want string }{
		{"hello", "307082e86d782819f7158db3d8a47546caeb750d5e8866c98620ba68b9bc8715"},
		{"The quick brown fox jumps over the lazy dog", "785d0d9b47e8cf5e34ed9bff2a5d52d392d388031bf24128db8cf6452a2dbead"},
		{"今天天气很好我们一起去公园散步吧然后回家吃饭", "441d725fe08b22dce2ded13bc5680bf76b6c3df267834600c0eab5f976d4049c"},
	}
	for _, tt := range tests {
		if got := sign(appKey, tt.q, testSalt, curtime, appSecret); got != tt.want {
			t.Errorf("sign(%q) = %s, want %s", tt.q, got, tt.want)
		}
	}
}

func TestMapLang(t *testing.T) {
	tests := map[string]string{"zh-Hans": "zh-CHS", "zh-Hant": "zh-CHT", "zh-TW": "zh-CHT", "pt-BR": "pt", "pt-PT": "pt", "en-GB": "en", "ja": "ja"}
	for in, want := range tests {
		if got := mapLang(language.MustParse(in)); got != want {
			t.Errorf("mapLang(%s) = %s, want %s", in, got, want)
		}
	}
	if got := mapLang(language.Und); got != "auto" {
		t.Errorf("mapLang(und) = %s", got)
	}
}

func newServer(t *testing.T, reply string, form *url.Values) *Translator {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api" {
			t.Errorf("request %s %s", r.Method, r.URL.Path)
		}
		r.ParseForm()
		*form = r.PostForm
		w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	svc, _ := New(config.ServiceConfig{Name: "youdao", Fields: map[string]string{"app_id": appKey, "app_secret": appSecret}}, srv.Client())
	tr := svc.(*Translator)
	tr.base = srv.URL
	tr.now = func() time.Time { return time.Unix(1700000000, 0) }
	tr.salt = func() string { return testSalt }
	return tr
}

func TestRequest(t *testing.T) {
	var form url.Values
	tr := newServer(t, `{"errorCode":"0","translation":["你好"],"l":"en2zh-CHS"}`, &form)
	out, err := tr.Translate(context.Background(), "hello", language.Und, language.MustParse("zh-Hans"))
	if err != nil || out != "你好" {
		t.Fatalf("got %q, %v", out, err)
	}
	want := map[string]string{
		"q": "hello", "from": "auto", "to": "zh-CHS", "appKey": appKey, "salt": testSalt,
		"curtime": curtime, "signType": "v3", "strict": "true",
		"sign": "307082e86d782819f7158db3d8a47546caeb750d5e8866c98620ba68b9bc8715",
	}
	for k, v := range want {
		if got := form.Get(k); got != v {
			t.Errorf("form %s = %q, want %q", k, got, v)
		}
	}
}

func TestErrors(t *testing.T) {
	tests := []struct{ reply, want string }{
		{`{"errorCode":"103","l":"en2zh-CHS"}`, "errorCode 103: text too long, max 5000 characters"},
		{`{"errorCode":"999"}`, "errorCode 999"},
		{`{"errorCode":"202"}`, "errorCode 202: signature check failed (check app_id and app_secret)"},
		{`{"errorCode":"0","translation":[]}`, "no translation in response"},
	}
	for _, tt := range tests {
		var form url.Values
		tr := newServer(t, tt.reply, &form)
		_, err := tr.Translate(context.Background(), "hello", language.English, language.Japanese)
		if err == nil || err.Error() != tt.want {
			t.Errorf("got %v, want %q", err, tt.want)
		}
	}
}
