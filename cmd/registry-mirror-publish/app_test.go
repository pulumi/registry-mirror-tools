package main

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pulumi/registry-mirror-tools/pkg/registrymirror"
)

type fakeCache struct {
	published map[string]bool
	err       error
}

func (f *fakeCache) IsPublished(spec registrymirror.PackageSpec) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	return f.published[spec.String()], nil
}

func (f *fakeCache) CacheStats() (int, int) { return 1, len(f.published) }

type fakePublisher struct {
	statuses map[string]string
	err      error
	gotSpecs []registrymirror.PackageSpec
	gotCfg   registrymirror.PublishConfig
}

func (f *fakePublisher) PublishWithProgress(specs []registrymirror.PackageSpec, progress registrymirror.ProgressFunc) ([]registrymirror.PublishResult, error) {
	f.gotSpecs = specs
	if f.err != nil {
		return nil, f.err
	}
	var results []registrymirror.PublishResult
	for i, spec := range specs {
		progress(i+1, len(specs), spec, nil)
		result := registrymirror.PublishResult{
			Package:    spec.Name,
			Version:    spec.Version,
			Status:     f.statuses[spec.Name],
			Reason:     "because",
			ConsoleURL: "https://app.example.com/$ORG/registry",
		}
		if spec.Name == "yaml" {
			result.RegistryYAML = "name: yaml"
		}
		progress(i+1, len(specs), spec, &result)
		results = append(results, result)
	}
	return results, nil
}

type fakePrompter struct {
	approved  []registrymirror.PackageSpec
	reviewErr error
	confirm   bool
	reviewed  []registrymirror.PackageSpec
	confirmed bool
}

func (f *fakePrompter) Review(specs []registrymirror.PackageSpec) ([]registrymirror.PackageSpec, error) {
	f.reviewed = specs
	return f.approved, f.reviewErr
}

func (f *fakePrompter) ConfirmPublish() bool {
	f.confirmed = true
	return f.confirm
}

type harness struct {
	app       *app
	stdout    *bytes.Buffer
	stderr    *bytes.Buffer
	cache     *fakeCache
	publisher *fakePublisher
	prompter  *fakePrompter

	newPublisherErr error
}

func newHarness(stdin string) *harness {
	h := &harness{
		stdout:    &bytes.Buffer{},
		stderr:    &bytes.Buffer{},
		cache:     &fakeCache{published: map[string]bool{}},
		publisher: &fakePublisher{statuses: map[string]string{}},
		prompter:  &fakePrompter{},
	}
	h.app = &app{
		env:      environment{apiURL: "https://api.example.com", token: "tok", githubToken: "gh"},
		stdin:    strings.NewReader(stdin),
		stdout:   h.stdout,
		stderr:   h.stderr,
		colors:   registrymirror.NewPlainColorWriter(),
		newCache: func(string, string) versionCache { return h.cache },
		newPublisher: func(cfg registrymirror.PublishConfig) (publisher, error) {
			h.publisher.gotCfg = cfg
			return h.publisher, h.newPublisherErr
		},
		prompter: h.prompter,
	}
	return h
}

const twoSpecs = "pulumi/pulumi/aws@6.0.0\npulumi/pulumi/gcp@7.0.0\n"

func TestRun_RequiresAPIURL(t *testing.T) {
	h := newHarness(twoSpecs)
	h.app.env.apiURL = ""

	err := h.app.run("/repo", options{})
	if err == nil || !strings.Contains(err.Error(), "PULUMI_API_URL is required") {
		t.Fatalf("error = %v, want PULUMI_API_URL required", err)
	}
}

func TestRun_RequiresTokenUnlessDryRun(t *testing.T) {
	h := newHarness(twoSpecs)
	h.app.env.token = ""

	err := h.app.run("/repo", options{})
	if err == nil || !strings.Contains(err.Error(), "PULUMI_ACCESS_TOKEN is required") {
		t.Fatalf("error = %v, want PULUMI_ACCESS_TOKEN required", err)
	}

	h = newHarness(twoSpecs)
	h.app.env.token = ""
	if err := h.app.run("/repo", options{dryRun: true}); err != nil {
		t.Fatalf("dry run without token: error = %v", err)
	}
}

func TestRun_NoInput(t *testing.T) {
	h := newHarness("\n")

	if err := h.app.run("/repo", options{}); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if !strings.Contains(h.stderr.String(), "No package versions to process") {
		t.Errorf("stderr = %q", h.stderr.String())
	}
	if h.publisher.gotSpecs != nil {
		t.Error("publisher was called with no input")
	}
}

func TestRun_InvalidInput(t *testing.T) {
	h := newHarness("garbage\n")

	err := h.app.run("/repo", options{})
	if err == nil || !strings.Contains(err.Error(), "failed to read input") {
		t.Fatalf("error = %v, want a read error", err)
	}
}

func TestRun_PassesConfigToPublisher(t *testing.T) {
	h := newHarness(twoSpecs)
	opts := options{noResolveDeps: true, maxDependencyDepth: 2, maxRetries: 4, concurrency: 8, dryRun: true}

	if err := h.app.run("/repo", opts); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	cfg := h.publisher.gotCfg
	if cfg.APIURL != "https://api.example.com" || cfg.Token != "tok" || cfg.GithubToken != "gh" || cfg.RegistryRepoPath != "/repo" {
		t.Errorf("connection config = %+v", cfg)
	}
	if !cfg.NoResolveDeps || cfg.MaxDependencyDepth != 2 || cfg.MaxRetries != 4 || cfg.Concurrency != 8 || !cfg.DryRun {
		t.Errorf("option config = %+v", cfg)
	}
	if cfg.PublishedVersionsCache != registrymirror.PublishedVersionsCache(h.cache) {
		t.Error("the cache was not handed to the publisher")
	}
}

func TestRun_ReportsEachStatusAndFailsOnFailure(t *testing.T) {
	h := newHarness("pulumi/pulumi/ok@1.0.0\npulumi/pulumi/dry@1.0.0\npulumi/pulumi/skip@1.0.0\npulumi/pulumi/yaml@1.0.0\npulumi/pulumi/bad@1.0.0\n")
	h.publisher.statuses = map[string]string{"ok": "published", "dry": "dry_run", "skip": "skipped", "yaml": "published", "bad": "failed"}

	err := h.app.run("/repo", options{})
	if err == nil || err.Error() != "1 packages failed" {
		t.Fatalf("error = %v, want 1 packages failed", err)
	}

	stderr := h.stderr.String()
	for _, want := range []string{
		"Published: https://app.example.com/$ORG/registry",
		"Dry run: would publish",
		"Skipped: because",
		"Failed: because",
		"[yaml] name: yaml",
		"Starting pulumi/pulumi/ok@1.0.0...",
		"Done. Published: 3, Skipped: 1, Failed: 1",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr missing %q:\n%s", want, stderr)
		}
	}
	if got := strings.Count(h.stdout.String(), "[output] "); got != 5 {
		t.Errorf("stdout has %d output lines, want 5", got)
	}
}

func TestRun_PublisherError(t *testing.T) {
	h := newHarness(twoSpecs)
	h.publisher.err = errors.New("boom")

	if err := h.app.run("/repo", options{}); err == nil || err.Error() != "boom" {
		t.Fatalf("error = %v, want boom", err)
	}
}

func TestRun_AttendedPublishesApprovedSpecs(t *testing.T) {
	h := newHarness(twoSpecs)
	h.cache.published["pulumi/pulumi/aws@6.0.0"] = true
	h.prompter.approved = []registrymirror.PackageSpec{{Source: "pulumi", Publisher: "pulumi", Name: "gcp", Version: "7.0.0"}}
	h.prompter.confirm = true
	h.publisher.statuses["gcp"] = "published"

	if err := h.app.run("/repo", options{attended: true}); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	if len(h.prompter.reviewed) != 1 || h.prompter.reviewed[0].Name != "gcp" {
		t.Errorf("reviewed = %v, want only the unpublished gcp", h.prompter.reviewed)
	}
	if len(h.publisher.gotSpecs) != 1 || h.publisher.gotSpecs[0].Name != "gcp" {
		t.Errorf("published = %v, want only gcp", h.publisher.gotSpecs)
	}
	for _, want := range []string{"Skipping 1 already-published versions", "Cache: 1 packages, 1 versions total", "[1/2] Checking aws...", "Publish 1 versions?"} {
		if !strings.Contains(h.stderr.String(), want) {
			t.Errorf("stderr missing %q:\n%s", want, h.stderr.String())
		}
	}
}

func TestRun_AttendedStopsEarly(t *testing.T) {
	approvedOne := []registrymirror.PackageSpec{{Name: "aws"}}

	tests := []struct {
		name      string
		published bool
		prompter  fakePrompter
		wantMsg   string
		wantAsked bool
	}{
		{name: "all already published", published: true, wantMsg: "All 2 package versions are already published"},
		{name: "user quits review", prompter: fakePrompter{approved: nil}, wantMsg: ""},
		{name: "nothing selected", prompter: fakePrompter{approved: []registrymirror.PackageSpec{}}, wantMsg: "No versions selected"},
		{name: "final confirmation declined", prompter: fakePrompter{approved: approvedOne, confirm: false}, wantMsg: "Cancelled", wantAsked: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(twoSpecs)
			if tt.published {
				h.cache.published["pulumi/pulumi/aws@6.0.0"] = true
				h.cache.published["pulumi/pulumi/gcp@7.0.0"] = true
			}
			*h.prompter = tt.prompter

			if err := h.app.run("/repo", options{attended: true}); err != nil {
				t.Fatalf("run() error = %v", err)
			}

			if h.publisher.gotSpecs != nil {
				t.Errorf("publisher was called with %v", h.publisher.gotSpecs)
			}
			if !strings.Contains(h.stderr.String(), tt.wantMsg) {
				t.Errorf("stderr missing %q:\n%s", tt.wantMsg, h.stderr.String())
			}
			if h.prompter.confirmed != tt.wantAsked {
				t.Errorf("final confirmation asked = %v, want %v", h.prompter.confirmed, tt.wantAsked)
			}
		})
	}
}

func TestRun_AttendedErrors(t *testing.T) {
	h := newHarness(twoSpecs)
	h.cache.err = errors.New("api down")
	err := h.app.run("/repo", options{attended: true})
	if err == nil || !strings.Contains(err.Error(), "failed to check published status for pulumi/pulumi/aws@6.0.0: api down") {
		t.Fatalf("error = %v, want a published-status error", err)
	}

	h = newHarness(twoSpecs)
	h.prompter.reviewErr = errors.New("no tty")
	if err := h.app.run("/repo", options{attended: true}); err == nil || err.Error() != "no tty" {
		t.Fatalf("error = %v, want the review error", err)
	}
}

func TestReadYes(t *testing.T) {
	tests := map[string]bool{"y\n": true, "YES\n": true, " y \n": true, "n\n": false, "\n": false, "maybe\n": false, "y": false}

	for input, want := range tests {
		if got := readYes(bufio.NewReader(strings.NewReader(input))); got != want {
			t.Errorf("readYes(%q) = %v, want %v", input, got, want)
		}
	}
}

func TestRootCmd_PassesFlagsToTheApp(t *testing.T) {
	h := newHarness(twoSpecs)
	cmd := newRootCmd(func() *app { return h.app })
	cmd.SetArgs([]string{"/repo", "--dry-run", "--no-resolve-deps", "--max-dependency-depth", "2", "--max-retries", "4", "--concurrency", "8"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	cfg := h.publisher.gotCfg
	if !cfg.DryRun || !cfg.NoResolveDeps || cfg.MaxDependencyDepth != 2 || cfg.MaxRetries != 4 || cfg.Concurrency != 8 {
		t.Errorf("config = %+v", cfg)
	}
}

func TestRootCmd_Defaults(t *testing.T) {
	h := newHarness(twoSpecs)
	cmd := newRootCmd(func() *app { return h.app })
	cmd.SetArgs([]string{"/repo"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	cfg := h.publisher.gotCfg
	if cfg.DryRun || cfg.NoResolveDeps || cfg.MaxDependencyDepth != 5 || cfg.MaxRetries != 3 || cfg.Concurrency != 4 {
		t.Errorf("config = %+v", cfg)
	}
	if h.prompter.reviewed != nil {
		t.Error("attended mode must be off by default")
	}
}

func TestRootCmd_AttendedFlag(t *testing.T) {
	h := newHarness(twoSpecs)
	cmd := newRootCmd(func() *app { return h.app })
	cmd.SetArgs([]string{"/repo", "--attended"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if len(h.prompter.reviewed) != 2 {
		t.Errorf("reviewed = %v, want both specs reviewed", h.prompter.reviewed)
	}
}

func TestRootCmd_RequiresExactlyOneRepository(t *testing.T) {
	h := newHarness(twoSpecs)
	cmd := newRootCmd(func() *app { return h.app })
	cmd.SetArgs(nil)
	cmd.SetErr(&bytes.Buffer{})

	if err := cmd.Execute(); err == nil {
		t.Error("expected an error without a repository argument")
	}
}

func TestProductionApp_ReadsTheEnvironment(t *testing.T) {
	t.Setenv("PULUMI_API_URL", "https://api.example.com")
	t.Setenv("PULUMI_ACCESS_TOKEN", "tok")
	t.Setenv("GITHUB_TOKEN", "gh")
	t.Setenv("CONSOLE_ORG", "acme")

	a := productionApp()

	want := environment{apiURL: "https://api.example.com", token: "tok", githubToken: "gh", consoleOrg: "acme"}
	if a.env != want {
		t.Errorf("env = %+v, want %+v", a.env, want)
	}
	if a.newCache("https://api.example.com", "tok") == nil || a.prompter == nil {
		t.Error("incomplete wiring")
	}
}

func TestRun_PublisherSetupError(t *testing.T) {
	h := newHarness(twoSpecs)
	h.newPublisherErr = errors.New("no mapping")

	if err := h.app.run("/repo", options{}); err == nil || err.Error() != "no mapping" {
		t.Fatalf("error = %v, want the setup error", err)
	}
}

func TestProductionApp_LoadsThePublisherMappingFromTheRegistryRepository(t *testing.T) {
	a := productionApp()

	if _, err := a.newPublisher(registrymirror.PublishConfig{RegistryRepoPath: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "failed to load publisher mapping") {
		t.Errorf("without a mapping file: error = %v", err)
	}

	repo := t.TempDir()
	dir := filepath.Join(repo, "tools", "resourcedocsgen", "pkg", "publishers")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "publisher-names.json"), []byte(`{"Pulumi":"pulumi"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if p, err := a.newPublisher(registrymirror.PublishConfig{RegistryRepoPath: repo}); err != nil || p == nil {
		t.Errorf("with a mapping file: got %v, %v", p, err)
	}
}

func TestRun_ChecksTheAPIURL(t *testing.T) {
	for _, tt := range []struct{ url, wantErr, wantURL string }{
		{"http://registry.internal.example", "must use https", ""},
		{"api.example.com", "absolute http(s) URL", ""},
		{"ftp://api.example.com", "absolute http(s) URL", ""},
		{"https://api.example.com/", "", "https://api.example.com"},
		{"http://localhost:8080", "", "http://localhost:8080"},
	} {
		h := newHarness(twoSpecs)
		h.app.env.apiURL = tt.url

		err := h.app.run("/repo", options{dryRun: true})

		if tt.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("%s: error = %v, want %q", tt.url, err, tt.wantErr)
			}
			continue
		}
		if err != nil || h.publisher.gotCfg.APIURL != tt.wantURL {
			t.Errorf("%s: error = %v, APIURL = %q, want %q", tt.url, err, h.publisher.gotCfg.APIURL, tt.wantURL)
		}
	}
}
