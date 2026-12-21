package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pulumi/registry-mirror-tools/pkg/registrymirror"
)

type fakeDiscoverer struct {
	resolveErr error
	discovered []registrymirror.PackageSpec
	gotOpts    registrymirror.DiscoverOptions
	closed     bool
}

func (f *fakeDiscoverer) ResolveSpec(spec registrymirror.PackageSpec) (registrymirror.PackageSpec, error) {
	if f.resolveErr != nil {
		return spec, f.resolveErr
	}
	spec.SchemaURL = "https://example.com/" + spec.Name + "/schema.json"
	return spec, nil
}

func (f *fakeDiscoverer) DiscoverWithProgress(opts registrymirror.DiscoverOptions, progress registrymirror.DiscoverProgressFunc) ([]registrymirror.PackageSpec, error) {
	f.gotOpts = opts
	progress(1, 2, "aws", nil)
	progress(2, 2, "aws", f.discovered)
	return f.discovered, nil
}

func (f *fakeDiscoverer) Close() error {
	f.closed = true
	return nil
}

type harness struct {
	app    *app
	stdout *bytes.Buffer
	stderr *bytes.Buffer
	disc   *fakeDiscoverer
}

func newHarness(stdin string, piped bool) *harness {
	h := &harness{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}, disc: &fakeDiscoverer{}}
	h.app = &app{
		stdin:      strings.NewReader(stdin),
		stdinPiped: piped,
		stdout:     h.stdout,
		stderr:     h.stderr,
		colors:     registrymirror.NewPlainColorWriter(),
		open:       func(string) (discoverer, error) { return h.disc, nil },
	}
	return h
}

func TestRun_DiscoversPackagesFromFlags(t *testing.T) {
	h := newHarness("", false)
	h.disc.discovered = []registrymirror.PackageSpec{
		{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "6.0.0"},
	}

	err := h.app.run("/repo", options{packages: "aws, gcp", versionRange: ">=6", minorCount: 1, majorCount: 2})
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}

	if got := h.disc.gotOpts.Packages; len(got) != 2 || got[0] != "aws" || got[1] != "gcp" {
		t.Errorf("Packages = %v, want [aws gcp]", got)
	}
	if h.disc.gotOpts.VersionRange != ">=6" || h.disc.gotOpts.MinorCount != 1 || h.disc.gotOpts.MajorCount != 2 {
		t.Errorf("options not passed through: %+v", h.disc.gotOpts)
	}
	if !strings.Contains(h.stdout.String(), `"name":"aws"`) {
		t.Errorf("stdout = %q, want the discovered spec", h.stdout.String())
	}
	if !strings.Contains(h.stderr.String(), "[2/2] aws: 1 versions") {
		t.Errorf("stderr = %q, want progress line", h.stderr.String())
	}
	if strings.Contains(h.stderr.String(), "[1/2]") {
		t.Errorf("stderr = %q, want no progress line for a package without specs", h.stderr.String())
	}
	if !h.disc.closed {
		t.Error("discoverer was not closed")
	}
}

func TestRun_ResolvesSpecsFromStdin(t *testing.T) {
	h := newHarness("pulumi/pulumi/aws@6.0.0\npulumi/pulumi/gcp@7.0.0\n", true)

	if err := h.app.run("/repo", options{}); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	lines := strings.Split(strings.TrimSpace(h.stdout.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("stdout has %d lines, want 2: %q", len(lines), h.stdout.String())
	}
	if !strings.Contains(lines[0], "https://example.com/aws/schema.json") {
		t.Errorf("first line = %q, want the resolved schema URL", lines[0])
	}
	if !strings.Contains(h.stderr.String(), "[2/2] Resolving pulumi/pulumi/gcp@7.0.0...") {
		t.Errorf("stderr = %q, want resolve progress", h.stderr.String())
	}
}

func TestRun_StdinResolveErrorIsAWarningAndSpecIsKept(t *testing.T) {
	h := newHarness("pulumi/pulumi/aws@6.0.0\n", true)
	h.disc.resolveErr = errors.New("no commit")

	if err := h.app.run("/repo", options{}); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	if !strings.Contains(h.stderr.String(), "warning: no commit") {
		t.Errorf("stderr = %q, want a warning", h.stderr.String())
	}
	if !strings.Contains(h.stdout.String(), `"name":"aws"`) {
		t.Errorf("stdout = %q, want the unresolved spec still written", h.stdout.String())
	}
}

func TestRun_RejectsStdinWithPackagesFlag(t *testing.T) {
	h := newHarness("pulumi/pulumi/aws@6.0.0\n", true)

	err := h.app.run("/repo", options{packages: "aws"})
	if err == nil || !strings.Contains(err.Error(), "cannot use both") {
		t.Fatalf("error = %v, want conflict between stdin and --packages", err)
	}
}

func TestRun_InvalidStdin(t *testing.T) {
	h := newHarness("not-a-spec\n", true)

	err := h.app.run("/repo", options{})
	if err == nil || !strings.Contains(err.Error(), "failed to parse stdin") {
		t.Fatalf("error = %v, want a parse error", err)
	}
}

func TestRun_OpenError(t *testing.T) {
	h := newHarness("", false)
	h.app.open = func(string) (discoverer, error) { return nil, errors.New("not a repo") }

	if err := h.app.run("/repo", options{}); err == nil || err.Error() != "not a repo" {
		t.Fatalf("error = %v, want the open error", err)
	}
}

func TestRun_UnknownFormat(t *testing.T) {
	h := newHarness("", false)
	h.disc.discovered = []registrymirror.PackageSpec{{Name: "aws"}}

	if err := h.app.run("/repo", options{format: "yaml"}); err == nil {
		t.Fatal("expected error for an unknown format")
	}
}

func TestRun_JSONArrayFormat(t *testing.T) {
	h := newHarness("", false)
	h.disc.discovered = []registrymirror.PackageSpec{{Name: "aws"}}

	if err := h.app.run("/repo", options{format: registrymirror.FormatJSONArray}); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if !strings.HasPrefix(h.stdout.String(), "[") {
		t.Errorf("stdout = %q, want a JSON array", h.stdout.String())
	}
}

func TestRootCmd_PassesFlagsToTheApp(t *testing.T) {
	h := newHarness("", false)
	h.disc.discovered = []registrymirror.PackageSpec{{Name: "aws"}}
	cmd := newRootCmd(func() *app { return h.app })
	cmd.SetArgs([]string{"/repo", "--packages", "aws,gcp", "--versions", ">=6", "--minor-count", "2", "--major-count", "3", "--format", "json-array"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	got := h.disc.gotOpts
	if len(got.Packages) != 2 || got.VersionRange != ">=6" || got.MinorCount != 2 || got.MajorCount != 3 {
		t.Errorf("options = %+v", got)
	}
	if !strings.HasPrefix(h.stdout.String(), "[") {
		t.Errorf("stdout = %q, want the json-array format", h.stdout.String())
	}
}

func TestRootCmd_DefaultsToNDJSON(t *testing.T) {
	h := newHarness("", false)
	h.disc.discovered = []registrymirror.PackageSpec{{Name: "aws"}}
	cmd := newRootCmd(func() *app { return h.app })
	cmd.SetArgs([]string{"/repo"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if !strings.HasPrefix(h.stdout.String(), "{") {
		t.Errorf("stdout = %q, want ndjson", h.stdout.String())
	}
}

func TestRootCmd_RequiresExactlyOneRepository(t *testing.T) {
	h := newHarness("", false)
	cmd := newRootCmd(func() *app { return h.app })
	cmd.SetArgs(nil)
	cmd.SetErr(&bytes.Buffer{})

	if err := cmd.Execute(); err == nil {
		t.Error("expected an error without a repository argument")
	}
}

func TestOpenDiscoverer(t *testing.T) {
	if _, err := openDiscoverer(t.TempDir()); err == nil || !strings.Contains(err.Error(), "failed to load publisher mapping") {
		t.Errorf("no mapping: error = %v", err)
	}

	repo := t.TempDir()
	mappingDir := filepath.Join(repo, "tools", "resourcedocsgen", "pkg", "publishers")
	if err := os.MkdirAll(mappingDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mappingDir, "publisher-names.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := openDiscoverer(repo); err == nil || !strings.Contains(err.Error(), "failed to initialize") {
		t.Errorf("not a git repository: error = %v", err)
	}

	if out, err := exec.Command("git", "-C", repo, "init", "--quiet").CombinedOutput(); err != nil {
		t.Skipf("git is not usable: %v: %s", err, out)
	}
	d, err := openDiscoverer(repo)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if err := d.Close(); err != nil {
		t.Errorf("Close() error = %v", err)
	}
}

func TestProductionApp_IsWired(t *testing.T) {
	a := productionApp()

	if a.stdin == nil || a.stdout == nil || a.stderr == nil || a.colors == nil || a.open == nil {
		t.Errorf("incomplete wiring: %+v", a)
	}
}
