package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/language"
)

// Run queries all services concurrently, each with its own timeout, and
// returns the results in the order of services.
func Run(ctx context.Context, services []Service, timeouts map[string]time.Duration, text string, source, target language.Tag) []Result {
	results := make([]Result, len(services))
	var wg sync.WaitGroup
	for i, svc := range services {
		wg.Go(func() {
			results[i] = runOne(ctx, svc, timeouts[svc.Name()], text, source, target)
		})
	}
	wg.Wait()
	return results
}

func runOne(ctx context.Context, svc Service, timeout time.Duration, text string, source, target language.Tag) (res Result) {
	name := svc.Name()
	res.Service = name
	fail := func(msg string) {
		msg = name + ": " + msg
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
	out, err := svc.Translate(ctx, text, source, target)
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
