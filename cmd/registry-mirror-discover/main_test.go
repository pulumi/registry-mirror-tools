package main

import (
	"testing"
)

func TestFlagValidationMissingRegistryRepo(t *testing.T) {
	registryRepo = ""
	majorCount = 0

	err := run(nil, nil)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	want := "--registry-repo or REGISTRY_REPO is required"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
}
