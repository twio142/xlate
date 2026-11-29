// Package youdao is the Youdao text translation adapter.
package youdao

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/language"

	"xlate/internal/config"
	"xlate/internal/service"
)

const defaultBase = "https://openapi.youdao.com"

// Translator calls Youdao's /api endpoint.
type Translator struct {
	name, appKey, appSecret, base string
	client                        *http.Client
	now                           func() time.Time
	salt                          func() string
}

// New builds the adapter from its configuration.
func New(cfg config.ServiceConfig, client *http.Client) (service.Service, error) {
	return &Translator{
		name:      cfg.Name,
		appKey:    cfg.Fields["app_id"],
		appSecret: cfg.Fields["app_secret"],
		base:      defaultBase,
		client:    client,
		now:       time.Now,
		salt:      rand.Text,
	}, nil
}

// Name implements service.Service.
func (t *Translator) Name() string { return t.name }

type response struct {
	ErrorCode   string   `json:"errorCode"`
	Translation []string `json:"translation"`
}

// Translate implements service.Service.
func (t *Translator) Translate(ctx context.Context, text string, source, target language.Tag) (string, error) {
	salt := t.salt()
	curtime := strconv.FormatInt(t.now().Unix(), 10)
	form := url.Values{
		"q":        {text},
		"from":     {mapLang(source)},
		"to":       {mapLang(target)},
		"appKey":   {t.appKey},
		"salt":     {salt},
		"curtime":  {curtime},
		"sign":     {sign(t.appKey, text, salt, curtime, t.appSecret)},
		"signType": {"v3"},
		"strict":   {"true"},
	}
	req, err := http.NewRequest(http.MethodPost, t.base+"/api", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var resp response
	if err := service.DoJSON(ctx, t.client, req, &resp, errorMessage); err != nil {
		return "", err
	}
	if resp.ErrorCode != "0" {
		return "", errors.New(codeMessage(resp.ErrorCode))
	}
	if len(resp.Translation) == 0 {
		return "", errors.New("no translation in response")
	}
	return resp.Translation[0], nil
}

func errorMessage(body []byte) string {
	var r response
	if json.Unmarshal(body, &r) != nil || r.ErrorCode == "" {
		return ""
	}
	return codeMessage(r.ErrorCode)
}

var codeMessages = map[string]string{
	"101": "missing required parameter",
	"102": "unsupported language",
	"103": "text too long, max 5000 characters",
	"108": "invalid app_id",
	"113": "query is empty",
	"202": "signature check failed (check app_id and app_secret)",
	"206": "invalid timestamp (check the system clock)",
	"207": "replayed request",
	"401": "account in arrears",
	"411": "rate limited",
}

func codeMessage(code string) string {
	if msg, ok := codeMessages[code]; ok {
		return "errorCode " + code + ": " + msg
	}
	return "errorCode " + code
}

// signInput truncates q for signing: q itself if at most 20 runes, else its
// first 10 runes, its rune count and its last 10 runes.
func signInput(q string) string {
	r := []rune(q)
	if len(r) <= 20 {
		return q
	}
	return string(r[:10]) + strconv.Itoa(len(r)) + string(r[len(r)-10:])
}

// sign is the v3 signature: lower-case hex SHA-256.
func sign(appKey, q, salt, curtime, appSecret string) string {
	sum := sha256.Sum256([]byte(appKey + signInput(q) + salt + curtime + appSecret))
	return hex.EncodeToString(sum[:])
}

func mapLang(t language.Tag) string {
	if t == language.Und {
		return "auto"
	}
	base, _ := t.Base()
	if base.String() == "zh" {
		if s, _ := t.Script(); s.String() == "Hant" {
			return "zh-CHT"
		}
		return "zh-CHS"
	}
	return base.String()
}
