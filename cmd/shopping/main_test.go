package main

import "testing"

func TestVersionDefault(t *testing.T) {
	if version != "dev" {
		t.Errorf("version %q", version)
	}
}
