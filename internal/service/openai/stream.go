package openai

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// maxLine caps a single SSE line.
const maxLine = 1 << 20

type chunk struct {
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
}

// readStream reads a chat completion as server-sent events, calls emit with
// each content chunk and returns the full content.
func readStream(r io.Reader, emit func(string)) (string, error) {
	var (
		out      strings.Builder
		data     []string
		done     bool
		finished bool
	)
	// dispatch handles one complete event.
	dispatch := func() error {
		if data == nil {
			return nil
		}
		payload := strings.Join(data, "\n")
		data = nil
		if payload == "[DONE]" {
			done = true
			return nil
		}
		var c chunk
		if err := json.Unmarshal([]byte(payload), &c); err != nil {
			return fmt.Errorf("decoding stream chunk: %w", err)
		}
		if c.Error != nil {
			if msg := strings.TrimSpace(c.Error.Message); msg != "" {
				return errors.New(msg)
			}
			return errors.New("stream error")
		}
		if len(c.Choices) == 0 {
			return nil
		}
		if s := c.Choices[0].Delta.Content; s != "" {
			out.WriteString(s)
			emit(s)
		}
		if c.Choices[0].FinishReason != nil {
			finished = true
		}
		return nil
	}

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), maxLine)
	for !done && sc.Scan() {
		line := sc.Text()
		if line == "" {
			if err := dispatch(); err != nil {
				return "", err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		if field == "data" {
			data = append(data, strings.TrimPrefix(value, " "))
		}
	}
	if !done {
		if err := sc.Err(); err != nil {
			return "", fmt.Errorf("reading stream: %w", err)
		}
		if err := dispatch(); err != nil {
			return "", err
		}
		if !done && !finished {
			return "", errors.New("stream ended unexpectedly")
		}
	}
	if strings.TrimSpace(out.String()) == "" {
		return "", errors.New("empty content in response")
	}
	return out.String(), nil
}
