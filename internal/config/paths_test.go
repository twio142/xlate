package config

import "testing"

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestXDGDir(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"set absolute", map[string]string{"HOME": "/home/u", "XDG_CONFIG_HOME": "/xdg"}, "/xdg"},
		{"unset", map[string]string{"HOME": "/home/u"}, "/home/u/.config"},
		{"empty", map[string]string{"HOME": "/home/u", "XDG_CONFIG_HOME": ""}, "/home/u/.config"},
		{"relative", map[string]string{"HOME": "/home/u", "XDG_CONFIG_HOME": "config"}, "/home/u/.config"},
	}
	for _, tt := range tests {
		if got := XDGDir(envMap(tt.env), "XDG_CONFIG_HOME", ".config"); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestDefaultPath(t *testing.T) {
	got := DefaultPath(envMap(map[string]string{"HOME": "/home/u"}))
	if want := "/home/u/.config/xlate/settings.json"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
