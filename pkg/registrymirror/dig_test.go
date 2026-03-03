package registrymirror

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	rmtesting "github.com/pulumi/registry-mirror-tools/pkg/registrymirror/testing"
)

var testDigPublishers = PublisherMapping{
	"Pulumi":      "pulumi",
	"Pulumiverse": "pulumiverse",
}

func setupDigTestDeps() (*rmtesting.FakeGitRepo, *rmtesting.FakeHTTPClient) {
	repo := rmtesting.NewFakeGitRepo()

	repo.AddFile("themes/default/data/registry/packages/testpkg.yaml",
		[]byte(rmtesting.SamplePackageYAML("testpkg", "1.0.0", "Pulumi")))
	repo.AddFile("themes/default/content/registry/packages/testpkg/_index.md",
		[]byte(rmtesting.SampleDocs("testpkg")))

	repo.AddFileVersion("themes/default/data/registry/packages/testpkg.yaml",
		"commit1", []byte(rmtesting.SamplePackageYAML("testpkg", "1.0.0", "Pulumi")))
	repo.AddFileVersion("themes/default/content/registry/packages/testpkg/_index.md",
		"commit1", []byte(rmtesting.SampleDocs("testpkg")))

	httpClient := rmtesting.NewFakeHTTPClient()
	httpClient.OnGet("/pulumi/pulumi-testpkg/v1.0.0/provider/cmd/pulumi-resource-testpkg/schema.json",
		[]byte(rmtesting.SampleSchema("testpkg", "1.0.0")))
	httpClient.OnGet("/pulumi/pulumi-testpkg/v1.0.0/docs/_index.md",
		[]byte(rmtesting.SampleDocs("testpkg")))

	return repo, httpClient
}

func TestDiggerDigOne(t *testing.T) {
	repo, httpClient := setupDigTestDeps()
	outputDir := t.TempDir()

	arch := NewGitArchaeologistWithRepo(repo)
	fetcher := NewFetcherWithClient(httpClient, "")

	digger := NewDigger(DigConfig{
		OutputDir:        outputDir,
		Arch:             arch,
		Fetcher:          fetcher,
		PublisherMapping: testDigPublishers,
	})

	spec := PackageSpec{
		Source:    "pulumi",
		Publisher: "pulumi",
		Name:      "testpkg",
		Version:   "1.0.0",
	}

	err := digger.Dig([]PackageSpec{spec})
	if err != nil {
		t.Fatalf("Dig() error = %v", err)
	}

	schemaPath := filepath.Join(outputDir, "testpkg", "1.0.0", "schema.json")
	if _, err := os.Stat(schemaPath); os.IsNotExist(err) {
		t.Error("schema.json not created")
	}

	docsPath := filepath.Join(outputDir, "testpkg", "1.0.0", "_index.md")
	if _, err := os.Stat(docsPath); os.IsNotExist(err) {
		t.Error("_index.md not created")
	}

	yamlPath := filepath.Join(outputDir, "testpkg", "1.0.0", "testpkg.yaml")
	if _, err := os.Stat(yamlPath); os.IsNotExist(err) {
		t.Error("testpkg.yaml not created")
	}

	manifestPath := filepath.Join(outputDir, "manifest.json")
	if _, err := os.Stat(manifestPath); os.IsNotExist(err) {
		t.Error("manifest.json not created")
	}

	manifestData, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("Failed to read manifest: %v", err)
	}

	var manifest Manifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		t.Fatalf("Failed to parse manifest: %v", err)
	}

	if len(manifest.Packages) != 1 {
		t.Errorf("Manifest has %d packages, want 1", len(manifest.Packages))
	}
	if manifest.Packages[0].Status != "ok" {
		t.Errorf("Package status = %q, want %q", manifest.Packages[0].Status, "ok")
	}
}

func TestDiggerSkipExisting(t *testing.T) {
	repo, httpClient := setupDigTestDeps()
	outputDir := t.TempDir()

	pkgDir := filepath.Join(outputDir, "testpkg", "1.0.0")
	if err := os.MkdirAll(pkgDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "testpkg.yaml"), []byte("existing"), 0644); err != nil {
		t.Fatal(err)
	}

	arch := NewGitArchaeologistWithRepo(repo)
	fetcher := NewFetcherWithClient(httpClient, "")

	digger := NewDigger(DigConfig{
		OutputDir:        outputDir,
		SkipExisting:     true,
		Arch:             arch,
		Fetcher:          fetcher,
		PublisherMapping: testDigPublishers,
	})

	spec := PackageSpec{
		Source:    "pulumi",
		Publisher: "pulumi",
		Name:      "testpkg",
		Version:   "1.0.0",
	}

	err := digger.Dig([]PackageSpec{spec})
	if err != nil {
		t.Fatalf("Dig() error = %v", err)
	}

	content, _ := os.ReadFile(filepath.Join(pkgDir, "testpkg.yaml"))
	if string(content) != "existing" {
		t.Error("Existing file was overwritten when SkipExisting=true")
	}
}

func TestDiggerVersionNotFound(t *testing.T) {
	repo, httpClient := setupDigTestDeps()
	outputDir := t.TempDir()

	arch := NewGitArchaeologistWithRepo(repo)
	fetcher := NewFetcherWithClient(httpClient, "")

	digger := NewDigger(DigConfig{
		OutputDir:        outputDir,
		Arch:             arch,
		Fetcher:          fetcher,
		PublisherMapping: testDigPublishers,
	})

	spec := PackageSpec{
		Source:    "pulumi",
		Publisher: "pulumi",
		Name:      "testpkg",
		Version:   "99.0.0",
	}

	err := digger.Dig([]PackageSpec{spec})
	if err != nil {
		t.Fatalf("Dig() error = %v", err)
	}

	manifestPath := filepath.Join(outputDir, "manifest.json")
	manifestData, _ := os.ReadFile(manifestPath)

	var manifest Manifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		t.Fatalf("Failed to unmarshal manifest: %v", err)
	}

	if len(manifest.Packages) != 1 {
		t.Fatalf("Expected 1 package in manifest")
	}
	if manifest.Packages[0].Status != "failed" {
		t.Errorf("Package status = %q, want %q", manifest.Packages[0].Status, "failed")
	}
}

func TestDiggerPublisherMismatch(t *testing.T) {
	repo, httpClient := setupDigTestDeps()
	outputDir := t.TempDir()

	arch := NewGitArchaeologistWithRepo(repo)
	fetcher := NewFetcherWithClient(httpClient, "")

	digger := NewDigger(DigConfig{
		OutputDir:        outputDir,
		Arch:             arch,
		Fetcher:          fetcher,
		PublisherMapping: testDigPublishers,
	})

	spec := PackageSpec{
		Source:    "pulumi",
		Publisher: "wrong-publisher",
		Name:      "testpkg",
		Version:   "1.0.0",
	}

	err := digger.Dig([]PackageSpec{spec})
	if err != nil {
		t.Fatalf("Dig() error = %v", err)
	}

	manifestPath := filepath.Join(outputDir, "manifest.json")
	manifestData, _ := os.ReadFile(manifestPath)

	var manifest Manifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		t.Fatalf("Failed to unmarshal manifest: %v", err)
	}

	if manifest.Packages[0].Status != "failed" {
		t.Errorf("Package status = %q, want %q for publisher mismatch", manifest.Packages[0].Status, "failed")
	}
}

func TestDiggerProgress(t *testing.T) {
	repo, httpClient := setupDigTestDeps()
	outputDir := t.TempDir()

	arch := NewGitArchaeologistWithRepo(repo)
	fetcher := NewFetcherWithClient(httpClient, "")

	digger := NewDigger(DigConfig{
		OutputDir:        outputDir,
		Arch:             arch,
		Fetcher:          fetcher,
		PublisherMapping: testDigPublishers,
	})

	spec := PackageSpec{
		Source:    "pulumi",
		Publisher: "pulumi",
		Name:      "testpkg",
		Version:   "1.0.0",
	}

	var progressCalls int
	progress := func(current, total int, spec PackageSpec, result *DigResult) {
		progressCalls++
	}

	err := digger.DigWithProgress([]PackageSpec{spec}, progress)
	if err != nil {
		t.Fatalf("DigWithProgress() error = %v", err)
	}

	if progressCalls != 2 {
		t.Errorf("Progress called %d times, want 2 (before and after)", progressCalls)
	}
}

func TestDiggerComponentDocs(t *testing.T) {
	repo := rmtesting.NewFakeGitRepo()

	repo.AddFile("themes/default/data/registry/packages/component.yaml",
		[]byte(rmtesting.SampleComponentYAML("component", "1.0.0", "Pulumiverse")))
	repo.AddFile("themes/default/content/registry/packages/component/_index.md",
		[]byte(rmtesting.SampleDocs("component")))

	repo.AddFileVersion("themes/default/data/registry/packages/component.yaml",
		"commit1", []byte(rmtesting.SampleComponentYAML("component", "1.0.0", "Pulumiverse")))
	repo.AddFileVersion("themes/default/content/registry/packages/component/_index.md",
		"commit1", []byte(rmtesting.SampleDocs("component")))

	httpClient := rmtesting.NewFakeHTTPClient()
	httpClient.OnGet("/pulumiverse/pulumi-component/v1.0.0/provider/cmd/pulumi-resource-component/schema.json",
		[]byte(rmtesting.SampleComponentSchema("component", "1.0.0")))

	outputDir := t.TempDir()

	arch := NewGitArchaeologistWithRepo(repo)
	fetcher := NewFetcherWithClient(httpClient, "")

	digger := NewDigger(DigConfig{
		OutputDir:        outputDir,
		Arch:             arch,
		Fetcher:          fetcher,
		PublisherMapping: testDigPublishers,
	})

	spec := PackageSpec{
		Source:    "pulumi",
		Publisher: "pulumiverse",
		Name:      "component",
		Version:   "1.0.0",
	}

	err := digger.Dig([]PackageSpec{spec})
	if err != nil {
		t.Fatalf("Dig() error = %v", err)
	}

	manifestPath := filepath.Join(outputDir, "manifest.json")
	manifestData, _ := os.ReadFile(manifestPath)

	var manifest Manifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		t.Fatalf("Failed to unmarshal manifest: %v", err)
	}

	if manifest.Packages[0].Status != "ok" {
		t.Errorf("Component package status = %q, want %q", manifest.Packages[0].Status, "ok")
	}
}

func TestAddFrontmatter(t *testing.T) {
	tests := []struct {
		name      string
		content   string
		sourceURL string
		wantStart string
	}{
		{
			name:      "with existing frontmatter",
			content:   "---\ntitle: Test\n---\n\nContent here",
			sourceURL: "https://example.com/doc.md",
			wantStart: "---\n# WARNING:",
		},
		{
			name:      "without frontmatter",
			content:   "# Just content\n\nNo frontmatter here",
			sourceURL: "https://example.com/doc.md",
			wantStart: "# Just content",
		},
		{
			name:      "with leading whitespace",
			content:   "\n\n---\ntitle: Test\n---\n\nContent",
			sourceURL: "https://example.com/doc.md",
			wantStart: "---\n# WARNING:",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := addFrontmatter(tt.content, tt.sourceURL)
			if len(got) < len(tt.wantStart) || got[:len(tt.wantStart)] != tt.wantStart {
				t.Errorf("addFrontmatter() starts with %q, want %q", got[:min(len(got), 20)], tt.wantStart)
			}
		})
	}
}

func TestCoalesce(t *testing.T) {
	tests := []struct {
		name   string
		values []string
		want   string
	}{
		{
			name:   "first non-empty",
			values: []string{"first", "second"},
			want:   "first",
		},
		{
			name:   "skip empty",
			values: []string{"", "second", "third"},
			want:   "second",
		},
		{
			name:   "all empty",
			values: []string{"", "", ""},
			want:   "",
		},
		{
			name:   "no values",
			values: []string{},
			want:   "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := coalesce(tt.values...)
			if got != tt.want {
				t.Errorf("coalesce() = %q, want %q", got, tt.want)
			}
		})
	}
}
