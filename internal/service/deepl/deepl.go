// Package deepl is the DeepL API v2 adapter.
package deepl

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"golang.org/x/text/language"

	"xlate/internal/config"
	"xlate/internal/service"
)

const (
	freeBase = "https://api-free.deepl.com"
	proBase  = "https://api.deepl.com"
)

// Translator calls DeepL's /v2/translate.
type Translator struct {
	name, key, base string
	client          *http.Client
}

// New builds the adapter. Keys ending in ":fx" use the free endpoint.
func New(cfg config.ServiceConfig, client *http.Client) (service.Service, error) {
	key := cfg.Fields["api_key"]
	return &Translator{name: cfg.Name, key: key, base: baseURL(key), client: client}, nil
}

func baseURL(key string) string {
	if strings.HasSuffix(key, ":fx") {
		return freeBase
	}
	return proBase
}

// Name implements service.Service.
func (t *Translator) Name() string { return t.name }

type request struct {
	Text       []string `json:"text"`
	TargetLang string   `json:"target_lang"`
	SourceLang string   `json:"source_lang,omitempty"`
}

type response struct {
	Translations []struct {
		Text string `json:"text"`
	} `json:"translations"`
}

// Translate implements service.Service.
func (t *Translator) Translate(ctx context.Context, text string, source, target language.Tag) (string, error) {
	body := request{Text: []string{text}, TargetLang: targetLang(target)}
	if source != language.Und {
		body.SourceLang = sourceLang(source)
	}
	b, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequest(http.MethodPost, t.base+"/v2/translate", bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "DeepL-Auth-Key "+t.key)
	var resp response
	if err := service.DoJSON(ctx, t.client, req, &resp, errorMessage); err != nil {
		return "", err
	}
	if len(resp.Translations) == 0 {
		return "", errors.New("no translations in response")
	}
	return resp.Translations[0].Text, nil
}

func errorMessage(body []byte) string {
	var e struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(body, &e)
	return e.Message
}

func sourceLang(t language.Tag) string {
	base, _ := t.Base()
	return strings.ToUpper(base.String())
}

func targetLang(t language.Tag) string {
	base, _ := t.Base()
	region, _ := t.Region()
	switch base.String() {
	case "en":
		if region.String() == "GB" {
			return "EN-GB"
		}
		return "EN-US"
	case "zh":
		if s, _ := t.Script(); s.String() == "Hant" {
			return "ZH-HANT"
		}
		return "ZH-HANS"
	case "pt":
		if region.String() == "PT" {
			return "PT-PT"
		}
		return "PT-BR"
	}
	return strings.ToUpper(base.String())
}
