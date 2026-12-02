package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/spf13/pflag"
	"golang.org/x/text/language"

	"xlate/internal/config"
	"xlate/internal/history"
	"xlate/internal/langs"
	"xlate/internal/service"
)

const (
	exitOK      = 0
	exitAllFail = 1
	exitUsage   = 2
)

type output struct {
	SourceLang   string           `json:"source_lang"`
	TargetLang   string           `json:"target_lang"`
	Translations []service.Result `json:"translations"`
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string, isTTY bool, reg service.Registry) int {
	usageErr := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "xlate: "+format+"\n", a...)
		return exitUsage
	}

	fs := pflag.NewFlagSet("xlate", pflag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: xlate [flags] [query]\n       echo query | xlate [flags]")
		fs.PrintDefaults()
	}
	srcFlag := fs.StringP("source_lang", "s", "auto", "source language code, or auto to detect it")
	tgtFlag := fs.StringP("target_lang", "t", "auto", "target language code, or auto to choose it")
	servicesFlag := fs.String("services", "", "comma-separated service names (default: all enabled)")
	cfgPath := fs.String("config", "", "path to settings.json")
	noHistory := fs.Bool("no-history", false, "do not write this invocation to history")
	stream := fs.Bool("stream", false, "print NDJSON events as results arrive")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, pflag.ErrHelp) {
			return exitOK
		}
		return usageErr("%v (see xlate --help)", err)
	}

	var query string
	switch fs.NArg() {
	case 0:
		b, err := io.ReadAll(stdin)
		if err != nil {
			return usageErr("reading stdin: %v", err)
		}
		query = strings.TrimSuffix(string(b), "\n")
	case 1:
		query = fs.Arg(0)
	default:
		return usageErr("expected one query argument, got %d; quote multi-word queries: xlate \"hello world\"", fs.NArg())
	}
	if strings.TrimSpace(query) == "" {
		return usageErr("empty query")
	}

	path := *cfgPath
	if path == "" {
		path = config.DefaultPath(getenv)
	}
	cfg, err := config.Load(path, getenv)
	if err != nil {
		return usageErr("%v", err)
	}

	source, autoSource, err := langs.ParseLang(*srcFlag)
	if err != nil {
		return usageErr("invalid --source_lang %q: %v", *srcFlag, err)
	}
	target, autoTarget, err := langs.ParseLang(*tgtFlag)
	if err != nil {
		return usageErr("invalid --target_lang %q: %v", *tgtFlag, err)
	}

	names, err := selectServices(cfg, *servicesFlag)
	if err != nil {
		return usageErr("%v", err)
	}
	client := &http.Client{}
	services := make([]service.Service, 0, len(names))
	timeouts := map[string]time.Duration{}
	for _, name := range names {
		sc := cfg.Services[name]
		svc, err := reg.Build(sc, client)
		if err != nil {
			return usageErr("%v", err)
		}
		services = append(services, svc)
		timeouts[name] = sc.Timeout
	}

	if autoSource {
		source = langs.NewDetector(cfg.Candidates(), cfg.OutsideThreshold).Detect(query)
	}
	if autoTarget {
		target = langs.SelectTarget(source, cfg.PrimaryLang, cfg.SecondaryLang)
	}

	out := output{SourceLang: source.String(), TargetLang: target.String()}
	if *stream {
		out.Translations = runStream(stdout, stderr, services, timeouts, query, source, target, names)
	} else {
		out.Translations = service.Run(context.Background(), services, timeouts, query, source, target)
		if err := writeJSON(stdout, out, isTTY); err != nil {
			fmt.Fprintf(stderr, "xlate: writing output: %v\n", err)
		}
	}

	if cfg.History && !*noHistory {
		e := history.Entry{Time: time.Now(), Query: query, SourceLang: out.SourceLang, TargetLang: out.TargetLang, Translations: out.Translations}
		if err := history.Append(history.DefaultPath(getenv), e); err != nil {
			fmt.Fprintf(stderr, "xlate: warning: writing history: %v\n", err)
		}
	}

	for _, r := range out.Translations {
		if r.Translation != nil {
			return exitOK
		}
	}
	return exitAllFail
}

// selectServices returns the services named in list (in order, without
// duplicates), or all enabled services sorted by name when list is empty.
// Naming a disabled service in list selects it anyway.
func selectServices(cfg *config.Config, list string) ([]string, error) {
	var names []string
	if list == "" {
		for name, sc := range cfg.Services {
			if sc.Enabled {
				names = append(names, name)
			}
		}
		slices.Sort(names)
		return names, nil
	}
	for name := range strings.SplitSeq(list, ",") {
		name = strings.TrimSpace(name)
		if name == "" || slices.Contains(names, name) {
			continue
		}
		sc, ok := cfg.Services[name]
		if !ok {
			return nil, fmt.Errorf("unknown service %q", name)
		}
		if !sc.Enabled {
			if err := sc.CheckRequired(); err != nil {
				return nil, err
			}
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, errors.New("--services lists no services")
	}
	return names, nil
}

type startEvent struct {
	Type       string   `json:"type"`
	SourceLang string   `json:"source_lang"`
	TargetLang string   `json:"target_lang"`
	Services   []string `json:"services"`
}

type deltaEvent struct {
	Type    string `json:"type"`
	Service string `json:"service"`
	Text    string `json:"text"`
}

type resultEvent struct {
	Type string `json:"type"`
	service.Result
}

// runStream prints the --stream NDJSON events and returns the results in the
// order of services. Only the first write error is reported.
func runStream(stdout, stderr io.Writer, services []service.Service, timeouts map[string]time.Duration, query string, source, target language.Tag, names []string) []service.Result {
	var werr error
	emit := func(v any) {
		if werr != nil {
			return
		}
		if werr = writeJSON(stdout, v, false); werr != nil {
			fmt.Fprintf(stderr, "xlate: writing output: %v\n", werr)
		}
	}
	emit(startEvent{Type: "start", SourceLang: source.String(), TargetLang: target.String(), Services: names})
	return service.RunStream(context.Background(), services, timeouts, query, source, target, service.StreamHandler{
		Delta:  func(name, chunk string) { emit(deltaEvent{Type: "delta", Service: name, Text: chunk}) },
		Result: func(r service.Result) { emit(resultEvent{Type: "result", Result: r}) },
	})
}

func writeJSON(w io.Writer, v any, indent bool) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if indent {
		enc.SetIndent("", "  ")
	}
	if err := enc.Encode(v); err != nil {
		return err
	}
	_, err := w.Write(buf.Bytes())
	return err
}
