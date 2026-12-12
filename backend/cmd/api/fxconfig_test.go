package main

import (
	"testing"
	"time"
)

func TestParseFXProviders(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{"empty defaults to off", "", "off", false},
		{"real", "real", "real", false},
		{"mock", "mock", "mock", false},
		{"off", "off", "off", false},
		{"unknown value", "fake", "", true},
		{"case sensitive", "Real", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseFXProviders(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseFXInterval(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    time.Duration
		wantErr bool
	}{
		{"empty defaults to 12h", "", 12 * time.Hour, false},
		{"valid", "30m", 30 * time.Minute, false},
		{"invalid duration", "soon", 0, true},
		{"zero", "0", 0, true},
		{"zero with unit", "0s", 0, true},
		{"negative", "-1h", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseFXInterval(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}
