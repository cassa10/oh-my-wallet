package main

import (
	"fmt"
	"time"
)

// parseFXProviders validates OMW_FX_PROVIDERS. Empty means "off".
func parseFXProviders(s string) (string, error) {
	switch s {
	case "":
		return "off", nil
	case "real", "mock", "off":
		return s, nil
	}
	return "", fmt.Errorf("unknown value %q, want real, mock or off", s)
}

// parseFXInterval validates OMW_FX_INTERVAL, a time.ParseDuration value. Empty means 12h; minimum 6h.
func parseFXInterval(s string) (time.Duration, error) {
	if s == "" {
		return 12 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, err
	}
	if d < 6*time.Hour {
		return 0, fmt.Errorf("must be >= 6h, got %s", d)
	}
	return d, nil
}
