package config

import "path/filepath"

// XDGDir returns $envVar if it is set and absolute, otherwise $HOME/fallback,
// following the XDG base directory spec.
func XDGDir(getenv func(string) string, envVar, fallback string) string {
	if d := getenv(envVar); d != "" && filepath.IsAbs(d) {
		return d
	}
	return filepath.Join(getenv("HOME"), fallback)
}

// DefaultPath is the default location of settings.json.
func DefaultPath(getenv func(string) string) string {
	return filepath.Join(XDGDir(getenv, "XDG_CONFIG_HOME", ".config"), "xlate", "settings.json")
}
