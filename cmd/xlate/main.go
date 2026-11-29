// Command xlate translates text with several services and prints JSON.
package main

import (
	"os"

	"golang.org/x/term"

	"xlate/internal/config"
	"xlate/internal/service"
	"xlate/internal/service/deepl"
	"xlate/internal/service/google"
	"xlate/internal/service/openai"
	"xlate/internal/service/youdao"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, os.Getenv, term.IsTerminal(int(os.Stdout.Fd())), defaultRegistry()))
}

func defaultRegistry() service.Registry {
	return service.Registry{
		config.TypeGoogle: google.New,
		config.TypeDeepL:  deepl.New,
		config.TypeYoudao: youdao.New,
		config.TypeOpenAI: openai.New,
	}
}
