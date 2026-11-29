package service

import (
	"fmt"
	"net/http"

	"xlate/internal/config"
)

// Factory builds a Service from its configuration.
type Factory func(cfg config.ServiceConfig, client *http.Client) (Service, error)

// Registry maps a service type to its factory.
type Registry map[string]Factory

// Build creates the service described by cfg.
func (r Registry) Build(cfg config.ServiceConfig, client *http.Client) (Service, error) {
	f, ok := r[cfg.Type]
	if !ok {
		return nil, fmt.Errorf("%s: unknown service type %q", cfg.Name, cfg.Type)
	}
	return f(cfg, client)
}
