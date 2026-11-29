// Package google is the Google Cloud Translation v2 adapter.
package google

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"

	"golang.org/x/text/language"

	"xlate/internal/config"
	"xlate/internal/service"
)

const defaultBase = "https://translation.googleapis.com"

// Translator calls Google Cloud Translation v2.
type Translator struct {
	name, key, base string
	client          *http.Client
}

// New builds the adapter from its configuration.
func New(cfg config.ServiceConfig, client *http.Client) (service.Service, error) {
	return &Translator{name: cfg.Name, key: cfg.Fields["api_key"], base: defaultBase, client: client}, nil
}

// Name implements service.Service.
func (t *Translator) Name() string { return t.name }

type request struct {
	Q      string `json:"q"`
	Target string `json:"target"`
	Source string `json:"source,omitempty"`
	Format string `json:"format"`
}

type response struct {
	Data struct {
		Translations []struct {
			TranslatedText string `json:"translatedText"`
		} `json:"translations"`
	} `json:"data"`
}

// Translate implements service.Service.
func (t *Translator) Translate(ctx context.Context, text string, source, target language.Tag) (string, error) {
	body := request{Q: text, Target: mapLang(target), Format: "text"}
	if source != language.Und {
		body.Source = mapLang(source)
	}
	b, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	u := t.base + "/language/translate/v2?key=" + url.QueryEscape(t.key)
	req, err := http.NewRequest(http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	var resp response
	if err := service.DoJSON(ctx, t.client, req, &resp, errorMessage); err != nil {
		return "", err
	}
	if len(resp.Data.Translations) == 0 {
		return "", errors.New("no translations in response")
	}
	return resp.Data.Translations[0].TranslatedText, nil
}

func errorMessage(body []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	return e.Error.Message
}

// mapLang converts a tag to Google's language code.
func mapLang(t language.Tag) string {
	base, _ := t.Base()
	switch base.String() {
	case "zh":
		if s, _ := t.Script(); s.String() == "Hant" {
			return "zh-TW"
		}
		return "zh-CN"
	case "pt":
		if r, _ := t.Region(); r.String() == "PT" {
			return "pt-PT"
		}
		return "pt-BR"
	}
	return base.String()
}
