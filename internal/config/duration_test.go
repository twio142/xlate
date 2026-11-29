package config

import (
	"encoding/json"
	"testing"
	"time"
)

func TestDuration(t *testing.T) {
	tests := []struct {
		in      string
		want    time.Duration
		wantErr bool
	}{
		{in: `"10s"`, want: 10 * time.Second},
		{in: `"1m30s"`, want: 90 * time.Second},
		{in: `10`, wantErr: true},
		{in: `"ten"`, wantErr: true},
	}
	for _, tt := range tests {
		var d Duration
		err := json.Unmarshal([]byte(tt.in), &d)
		if tt.wantErr {
			if err == nil {
				t.Errorf("%s: want error, got %s", tt.in, d.Duration)
			}
			continue
		}
		if err != nil || d.Duration != tt.want {
			t.Errorf("%s: got %s, %v; want %s", tt.in, d.Duration, err, tt.want)
		}
	}
}
