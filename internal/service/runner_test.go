package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"golang.org/x/text/language"
)

type fake struct {
	name  string
	out   string
	err   error
	delay time.Duration
	block bool
	panic bool
}

func (f fake) Name() string { return f.name }

func (f fake) Translate(ctx context.Context, text string, source, target language.Tag) (string, error) {
	if f.panic {
		panic("kaboom")
	}
	if f.block {
		<-ctx.Done()
		return "", ctx.Err()
	}
	time.Sleep(f.delay)
	return f.out, f.err
}

func run(services ...Service) []Result {
	timeouts := map[string]time.Duration{}
	for _, s := range services {
		timeouts[s.Name()] = time.Second
	}
	return Run(context.Background(), services, timeouts, "hello", language.English, language.Japanese)
}

func TestRunOrder(t *testing.T) {
	res := run(fake{name: "slow", out: "1", delay: 50 * time.Millisecond}, fake{name: "fast", out: "2"})
	if res[0].Service != "slow" || res[1].Service != "fast" || *res[0].Translation != "1" || *res[1].Translation != "2" {
		t.Errorf("order: %+v", res)
	}
}

func TestRunErrorPrefix(t *testing.T) {
	res := run(fake{name: "svc", err: errors.New("boom")})
	if res[0].Translation != nil || res[0].Error == nil || *res[0].Error != "svc: boom" {
		t.Errorf("got %+v", res[0])
	}
}

func TestRunTrim(t *testing.T) {
	res := run(fake{name: "svc", out: "  你好\n"})
	if res[0].Translation == nil || *res[0].Translation != "你好" || res[0].Error != nil {
		t.Errorf("got %+v", res[0])
	}
}

func TestRunTimeout(t *testing.T) {
	start := time.Now()
	services := []Service{fake{name: "stuck", block: true}, fake{name: "ok", out: "x"}}
	timeouts := map[string]time.Duration{"stuck": 50 * time.Millisecond, "ok": time.Second}
	res := Run(context.Background(), services, timeouts, "hello", language.Und, language.English)
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Errorf("Run took %s", elapsed)
	}
	if res[0].Error == nil || *res[0].Error != "stuck: timed out after 50ms" {
		t.Errorf("stuck: %+v", res[0])
	}
	if res[1].Translation == nil || *res[1].Translation != "x" {
		t.Errorf("ok: %+v", res[1])
	}
}

func TestRunPanic(t *testing.T) {
	res := run(fake{name: "bad", panic: true}, fake{name: "good", out: "y"})
	if res[0].Error == nil || *res[0].Error != "bad: panic: kaboom" || res[0].Translation != nil {
		t.Errorf("bad: %+v", res[0])
	}
	if res[1].Translation == nil || *res[1].Translation != "y" {
		t.Errorf("good: %+v", res[1])
	}
}

func TestResultJSON(t *testing.T) {
	res := run(fake{name: "a", out: "x"}, fake{name: "b", err: errors.New("e")})
	got, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"service":"a","translation":"x","error":null},{"service":"b","translation":null,"error":"b: e"}]`
	if string(got) != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
