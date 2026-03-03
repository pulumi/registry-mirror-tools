package main

import (
	"testing"

	"github.com/pulumi/registry-mirror-tools/pkg/registrymirror"
)

func TestOutputFormatValidation(t *testing.T) {
	outputFormat = "invalid"
	specs := []registrymirror.PackageSpec{{Name: "test"}}
	err := outputSpecs(specs)
	if err == nil {
		t.Fatal("expected error for invalid format")
	}
}
