package main

import "testing"

func TestShortVersion(t *testing.T) {
	for v, want := range map[string]string{
		"v0.5.0":      "v0.5.0",
		"v1.0.0-rc.1": "v1.0.0-rc.1",
		"v0.4.1-0.20261219150405-6ae9d30abcde+dirty": "dev 6ae9d30",
		"devel": "devel",
	} {
		if got := shortVersion(v); got != want {
			t.Errorf("%s: got %q, want %q", v, got, want)
		}
	}
}
