package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/pulumi/registry-mirror-tools/pkg/registrymirror"
)

type fakeProber struct {
	schemaURLs  map[string]string
	err         error
	concurrency int
}

func (f *fakeProber) ProbeSpecs(specs []registrymirror.PackageSpec, progress func(int, int)) ([]registrymirror.PackageSpec, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make([]registrymirror.PackageSpec, len(specs))
	for i, spec := range specs {
		progress(i+1, len(specs))
		spec.SchemaURL = f.schemaURLs[spec.Name]
		out[i] = spec
	}
	return out, nil
}

func newTestApp(stdin string, piped bool, fake *fakeProber) (*app, *bytes.Buffer, *bytes.Buffer) {
	stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
	return &app{
		stdin:      strings.NewReader(stdin),
		stdinPiped: piped,
		stdout:     stdout,
		stderr:     stderr,
		colors:     registrymirror.NewPlainColorWriter(),
		newProber: func(concurrency int) prober {
			fake.concurrency = concurrency
			return fake
		},
	}, stdout, stderr
}

func TestRun_OutputsOnlySpecsWithSchema(t *testing.T) {
	p := &fakeProber{schemaURLs: map[string]string{"aws": "https://example.com/aws.json"}}
	a, stdout, stderr := newTestApp("pulumi/pulumi/aws@6.0.0\npulumi/pulumi/gcp@7.0.0\n", true, p)

	if err := a.run(options{concurrency: 3}); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	if p.concurrency != 3 {
		t.Errorf("concurrency = %d, want 3", p.concurrency)
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], "aws.json") {
		t.Errorf("stdout = %q, want only the aws spec", stdout.String())
	}
	if !strings.Contains(stderr.String(), "[2/2] Probing pulumi/pulumi/gcp@7.0.0...") {
		t.Errorf("stderr = %q, want probe progress", stderr.String())
	}
	if !strings.Contains(stderr.String(), "pulumi/pulumi/gcp@7.0.0: schema not found, skipping") {
		t.Errorf("stderr = %q, want a skip notice for gcp", stderr.String())
	}
}

func TestRun_RequiresStdin(t *testing.T) {
	a, _, _ := newTestApp("", false, &fakeProber{})

	err := a.run(options{})
	if err == nil || !strings.Contains(err.Error(), "no input") {
		t.Fatalf("error = %v, want a no-input error", err)
	}
}

func TestRun_EmptyStdinDoesNothing(t *testing.T) {
	a, stdout, _ := newTestApp("  \n", true, &fakeProber{err: errors.New("must not be called")})

	if err := a.run(options{}); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.String())
	}
}

func TestRun_InvalidStdin(t *testing.T) {
	a, _, _ := newTestApp("garbage\n", true, &fakeProber{})

	err := a.run(options{})
	if err == nil || !strings.Contains(err.Error(), "failed to parse stdin") {
		t.Fatalf("error = %v, want a parse error", err)
	}
}

func TestRun_ProbeError(t *testing.T) {
	a, _, _ := newTestApp("pulumi/pulumi/aws@6.0.0\n", true, &fakeProber{err: errors.New("rate limited")})

	if err := a.run(options{}); err == nil || err.Error() != "rate limited" {
		t.Fatalf("error = %v, want the probe error", err)
	}
}

func TestRun_UnknownFormat(t *testing.T) {
	p := &fakeProber{schemaURLs: map[string]string{"aws": "https://example.com/aws.json"}}
	a, _, _ := newTestApp("pulumi/pulumi/aws@6.0.0\n", true, p)

	if err := a.run(options{format: "yaml"}); err == nil {
		t.Fatal("expected error for an unknown format")
	}
}

func TestRootCmd_PassesFlagsToTheApp(t *testing.T) {
	p := &fakeProber{schemaURLs: map[string]string{"aws": "https://example.com/aws.json"}}
	a, stdout, _ := newTestApp("pulumi/pulumi/aws@6.0.0\n", true, p)
	cmd := newRootCmd(func() *app { return a })
	cmd.SetArgs([]string{"--concurrency", "5", "--format", "json-array"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if p.concurrency != 5 {
		t.Errorf("concurrency = %d, want 5", p.concurrency)
	}
	if !strings.HasPrefix(stdout.String(), "[") {
		t.Errorf("stdout = %q, want json-array", stdout.String())
	}
}

func TestRootCmd_Defaults(t *testing.T) {
	p := &fakeProber{schemaURLs: map[string]string{"aws": "https://example.com/aws.json"}}
	a, stdout, _ := newTestApp("pulumi/pulumi/aws@6.0.0\n", true, p)
	cmd := newRootCmd(func() *app { return a })
	cmd.SetArgs(nil)

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if p.concurrency != 2 || !strings.HasPrefix(stdout.String(), "{") {
		t.Errorf("concurrency = %d, stdout = %q, want 2 and ndjson", p.concurrency, stdout.String())
	}
}

func TestNewGitHubProber(t *testing.T) {
	if newGitHubProber(3) == nil {
		t.Error("newGitHubProber() = nil")
	}
}

func TestProductionApp_IsWired(t *testing.T) {
	a := productionApp()

	if a.stdin == nil || a.stdout == nil || a.stderr == nil || a.colors == nil || a.newProber == nil {
		t.Errorf("incomplete wiring: %+v", a)
	}
}
