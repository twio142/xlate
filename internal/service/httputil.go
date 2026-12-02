package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const maxBody = 10 << 20

// DoJSON sends req and decodes a 2xx JSON response into out. On any other
// status it returns "HTTP <status>: <message>", where the message comes from
// extract (if it returns non-empty), else the first 200 bytes of the body,
// else the status text.
func DoJSON(ctx context.Context, client *http.Client, req *http.Request, out any, extract func(body []byte) string) error {
	resp, err := Do(ctx, client, req, extract)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return DecodeJSON(resp.Body, out)
}

// Do sends req and returns the response if its status is 2xx; the caller
// closes the body. Any other status is an error formatted as in DoJSON.
func Do(ctx context.Context, client *http.Client, req *http.Request, extract func(body []byte) string) (*http.Response, error) {
	resp, err := client.Do(req.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 200 && resp.StatusCode <= 299 {
		return resp, nil
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("reading response: %w", err)
	}
	return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, errorMessage(resp.StatusCode, body, extract))
}

// DecodeJSON reads a response body (up to 10 MiB) and decodes it into out.
func DecodeJSON(r io.Reader, out any) error {
	body, err := io.ReadAll(io.LimitReader(r, maxBody))
	if err != nil {
		return fmt.Errorf("reading response: %w", err)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decoding response: %w", err)
	}
	return nil
}

func errorMessage(status int, body []byte, extract func([]byte) string) string {
	if extract != nil {
		if msg := strings.TrimSpace(extract(body)); msg != "" {
			return msg
		}
	}
	if len(body) > 200 {
		body = body[:200]
	}
	if msg := strings.TrimSpace(strings.ToValidUTF8(string(body), "")); msg != "" {
		return msg
	}
	if text := http.StatusText(status); text != "" {
		return text
	}
	return "no response body"
}
