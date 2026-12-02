package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/language"
)

// Run queries all services concurrently, each with its own timeout, and
// returns the results in the order of services.
func Run(ctx context.Context, services []Service, timeouts map[string]time.Duration, text string, source, target language.Tag) []Result {
	return runAll(ctx, services, timeouts, text, source, target, nil)
}

// StreamHandler receives events from RunStream. Calls are serialized, so a
// handler may write to a shared writer without locking.
type StreamHandler struct {
	// Delta receives the next non-empty chunk of a streaming service's
	// translation, with the translation's leading whitespace dropped.
	Delta func(service, chunk string)
	// Result receives each service's outcome as it completes.
	Result func(Result)
}

// RunStream is Run with events: services implementing Streamer report their
// partial output through h.Delta, and every result is passed to h.Result as
// soon as it is known. It returns the results in the order of services.
func RunStream(ctx context.Context, services []Service, timeouts map[string]time.Duration, text string, source, target language.Tag, h StreamHandler) []Result {
	return runAll(ctx, services, timeouts, text, source, target, &h)
}

func runAll(ctx context.Context, services []Service, timeouts map[string]time.Duration, text string, source, target language.Tag, h *StreamHandler) []Result {
	results := make([]Result, len(services))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i, svc := range services {
		wg.Go(func() {
			translate := svc.Translate
			if st, ok := svc.(Streamer); ok && h != nil && h.Delta != nil {
				translate = func(ctx context.Context, text string, source, target language.Tag) (string, error) {
					return st.TranslateStream(ctx, text, source, target, deltaEmitter(&mu, svc.Name(), h.Delta))
				}
			}
			results[i] = runOne(ctx, svc.Name(), translate, timeouts[svc.Name()], text, source, target)
			if h != nil && h.Result != nil {
				mu.Lock()
				defer mu.Unlock()
				h.Result(results[i])
			}
		})
	}
	wg.Wait()
	return results
}

// deltaEmitter returns an emit function that drops the translation's leading
// whitespace and empty chunks and calls delta under mu.
func deltaEmitter(mu *sync.Mutex, name string, delta func(service, chunk string)) func(string) {
	started := false
	return func(chunk string) {
		if !started {
			chunk = strings.TrimLeftFunc(chunk, unicode.IsSpace)
			started = chunk != ""
		}
		if chunk == "" {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		delta(name, chunk)
	}
}

type translateFunc func(ctx context.Context, text string, source, target language.Tag) (string, error)

func runOne(ctx context.Context, name string, translate translateFunc, timeout time.Duration, text string, source, target language.Tag) (res Result) {
	res.Service = name
	fail := func(msg string) {
		res.Translation, res.Error = nil, &msg
	}
	defer func() {
		if r := recover(); r != nil {
			fail(fmt.Sprintf("panic: %v", r))
		}
	}()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	out, err := translate(ctx, text, source, target)
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		fail("timed out after " + timeout.String())
	case err != nil:
		fail(err.Error())
	default:
		out = strings.TrimSpace(out)
		res.Translation = &out
	}
	return res
}
