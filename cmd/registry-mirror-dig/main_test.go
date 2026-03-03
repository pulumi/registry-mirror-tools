package main

import (
	"bufio"
	"encoding/json"
	"strings"
	"testing"

	"github.com/pulumi/registry-mirror-tools/pkg/registrymirror"
)

func TestReadSpecsJSON(t *testing.T) {
	input := `[{"source":"pulumi","publisher":"pulumi","name":"aws","version":"6.0.0"}]`
	specs, err := parseSpecs(input)
	if err != nil {
		t.Fatalf("parseSpecs() error = %v", err)
	}

	if len(specs) != 1 {
		t.Fatalf("len(specs) = %d, want 1", len(specs))
	}

	if specs[0].Name != "aws" {
		t.Errorf("specs[0].Name = %q, want %q", specs[0].Name, "aws")
	}
}

func TestReadSpecsLines(t *testing.T) {
	input := `pulumi/pulumi/aws@6.0.0
pulumi/pulumi/gcp@7.0.0
# comment
pulumi/pulumiverse/acme@1.0.0`

	specs, err := parseSpecs(input)
	if err != nil {
		t.Fatalf("parseSpecs() error = %v", err)
	}

	if len(specs) != 3 {
		t.Fatalf("len(specs) = %d, want 3", len(specs))
	}

	expected := []string{"aws", "gcp", "acme"}
	for i, name := range expected {
		if specs[i].Name != name {
			t.Errorf("specs[%d].Name = %q, want %q", i, specs[i].Name, name)
		}
	}
}

func TestReadSpecsEmpty(t *testing.T) {
	input := ""
	specs, err := parseSpecs(input)
	if err != nil {
		t.Fatalf("parseSpecs() error = %v", err)
	}

	if specs != nil {
		t.Errorf("specs = %v, want nil", specs)
	}
}

func TestReadSpecsInvalid(t *testing.T) {
	input := "not-valid-format"
	_, err := parseSpecs(input)
	if err == nil {
		t.Fatal("expected error for invalid format")
	}
}

func parseSpecs(input string) ([]registrymirror.PackageSpec, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return nil, nil
	}

	if strings.HasPrefix(input, "[") {
		var specs []registrymirror.PackageSpec
		if err := json.Unmarshal([]byte(input), &specs); err != nil {
			return nil, err
		}
		return specs, nil
	}

	var specs []registrymirror.PackageSpec
	scanner := bufio.NewScanner(strings.NewReader(input))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		spec, err := registrymirror.ParsePackageSpec(line)
		if err != nil {
			return nil, err
		}
		specs = append(specs, spec)
	}

	return specs, scanner.Err()
}
