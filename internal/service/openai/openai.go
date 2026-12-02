// Package openai is the adapter for OpenAI-compatible chat completion APIs.
package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strings"

	"golang.org/x/text/language"

	"xlate/internal/config"
	"xlate/internal/langs"
	"xlate/internal/service"
)

// DefaultPrompt is the system prompt used when none is configured.
const DefaultPrompt = "You are a translation engine. Translate the user's text from {source_lang} to {target_lang}. Output only the translation, with no explanations, quotes, or notes."

// Translator calls {base_url}/chat/completions.
type Translator struct {
	name, url, key, model, prompt string
	temperature                   *float64
	client                        *http.Client
}

// New builds the adapter from its configuration.
func New(cfg config.ServiceConfig, client *http.Client) (service.Service, error) {
	prompt := cfg.Fields["prompt"]
	if prompt == "" {
		prompt = DefaultPrompt
	}
	return &Translator{
		name:        cfg.Name,
		url:         strings.TrimRight(cfg.Fields["base_url"], "/") + "/chat/completions",
		key:         cfg.Fields["api_key"],
		model:       cfg.Fields["model"],
		prompt:      prompt,
		temperature: cfg.Temperature,
		client:      client,
	}, nil
}

// Name implements service.Service.
func (t *Translator) Name() string { return t.name }

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type request struct {
	Model       string    `json:"model"`
	Messages    []message `json:"messages"`
	Temperature *float64  `json:"temperature,omitempty"`
	Stream      bool      `json:"stream"`
}

type response struct {
	Choices []struct {
		Message struct {
			Content *string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

// Translate implements service.Service.
func (t *Translator) Translate(ctx context.Context, text string, source, target language.Tag) (string, error) {
	req, err := t.newRequest(text, source, target, false)
	if err != nil {
		return "", err
	}
	var resp response
	if err := service.DoJSON(ctx, t.client, req, &resp, errorMessage); err != nil {
		return "", err
	}
	return resp.content()
}

// TranslateStream implements service.Streamer. A server that ignores
// "stream" and replies with plain JSON is handled as in Translate, without
// calling emit.
func (t *Translator) TranslateStream(ctx context.Context, text string, source, target language.Tag, emit func(string)) (string, error) {
	req, err := t.newRequest(text, source, target, true)
	if err != nil {
		return "", err
	}
	resp, err := service.Do(ctx, t.client, req, errorMessage)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if mt, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); mt != "text/event-stream" {
		var r response
		if err := service.DecodeJSON(resp.Body, &r); err != nil {
			return "", err
		}
		return r.content()
	}
	return readStream(resp.Body, emit)
}

func (t *Translator) newRequest(text string, source, target language.Tag, stream bool) (*http.Request, error) {
	b, err := json.Marshal(request{
		Model: t.model,
		Messages: []message{
			{Role: "system", Content: renderPrompt(t.prompt, source, target)},
			{Role: "user", Content: text},
		},
		Temperature: t.temperature,
		Stream:      stream,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, t.url, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	}
	if t.key != "" {
		req.Header.Set("Authorization", "Bearer "+t.key)
	}
	return req, nil
}

func (r response) content() (string, error) {
	if len(r.Choices) == 0 {
		return "", errors.New("no choices in response")
	}
	c := r.Choices[0].Message.Content
	if c == nil || strings.TrimSpace(*c) == "" {
		return "", errors.New("empty content in response")
	}
	return *c, nil
}

func renderPrompt(prompt string, source, target language.Tag) string {
	return strings.NewReplacer(
		"{source_lang}", langs.EnglishName(source),
		"{target_lang}", langs.EnglishName(target),
	).Replace(prompt)
}

func errorMessage(body []byte) string {
	var e struct {
		Error struct {
			Message string          `json:"message"`
			Code    json.RawMessage `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	return e.Error.Message
}
