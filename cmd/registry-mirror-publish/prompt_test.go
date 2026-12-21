package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pulumi/registry-mirror-tools/pkg/registrymirror"
)

func prompterReading(t *testing.T, input string) (*ttyPrompter, *bytes.Buffer) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tty")
	if err := os.WriteFile(path, []byte(input), 0o600); err != nil {
		t.Fatal(err)
	}
	out := &bytes.Buffer{}
	return &ttyPrompter{
		stderr:  out,
		colors:  registrymirror.NewPlainColorWriter(),
		openTTY: func() (*os.File, error) { return os.Open(path) },
	}, out
}

func TestTTYPrompter_Review(t *testing.T) {
	p, out := prompterReading(t, "y\ns\n")
	specs := []registrymirror.PackageSpec{{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "6.0.0"}, {Source: "pulumi", Publisher: "pulumi", Name: "gcp", Version: "7.0.0"}}

	approved, err := p.Review(specs)
	if err != nil {
		t.Fatalf("Review() error = %v", err)
	}

	if len(approved) != 1 || approved[0].Name != "aws" {
		t.Errorf("approved = %v, want only aws", approved)
	}
	if !strings.Contains(out.String(), "2 package versions to review") {
		t.Errorf("output = %q", out.String())
	}
}

func TestTTYPrompter_ReviewWithoutATerminal(t *testing.T) {
	p := &ttyPrompter{stderr: &bytes.Buffer{}, colors: registrymirror.NewPlainColorWriter(), openTTY: func() (*os.File, error) { return nil, os.ErrNotExist }}

	if _, err := p.Review([]registrymirror.PackageSpec{{Name: "aws"}}); err == nil || !strings.Contains(err.Error(), "cannot open /dev/tty") {
		t.Errorf("error = %v", err)
	}
	if p.ConfirmPublish() {
		t.Error("ConfirmPublish() = true without a terminal")
	}
}

func TestTTYPrompter_ConfirmPublish(t *testing.T) {
	tests := map[string]bool{"y\n": true, "yes\n": true, "n\n": false, "": false}

	for input, want := range tests {
		p, _ := prompterReading(t, input)
		if got := p.ConfirmPublish(); got != want {
			t.Errorf("ConfirmPublish(%q) = %v, want %v", input, got, want)
		}
	}
}

func TestOpenControllingTerminal(t *testing.T) {
	tty, err := openControllingTerminal()
	if err != nil {
		t.Skipf("no controlling terminal: %v", err)
	}
	_ = tty.Close()
}
