package registrymirror

import (
	"strings"
	"testing"

	rmtesting "github.com/pulumi/registry-mirror-tools/pkg/registrymirror/testing"
)

var testPublishers = PublisherMapping{
	"Pulumi":      "pulumi",
	"Pulumiverse": "pulumiverse",
}

func setupDiscoverTestRepo() *rmtesting.FakeGitRepo {
	repo := rmtesting.NewFakeGitRepo()

	repo.AddFile("themes/default/data/registry/packages/aws.yaml",
		[]byte(rmtesting.SamplePackageYAML("aws", "6.0.0", "Pulumi")))
	repo.AddFile("themes/default/data/registry/packages/random.yaml",
		[]byte(rmtesting.SamplePackageYAML("random", "4.0.0", "Pulumi")))

	repo.AddFileVersion("themes/default/data/registry/packages/aws.yaml",
		"c1", []byte(rmtesting.SamplePackageYAML("aws", "6.0.0", "Pulumi")))
	repo.AddFileVersion("themes/default/data/registry/packages/aws.yaml",
		"c2", []byte(rmtesting.SamplePackageYAML("aws", "5.0.0", "Pulumi")))
	repo.AddFileVersion("themes/default/data/registry/packages/aws.yaml",
		"c3", []byte(rmtesting.SamplePackageYAML("aws", "4.0.0", "Pulumi")))
	repo.AddFileVersion("themes/default/data/registry/packages/aws.yaml",
		"c4", []byte(rmtesting.SamplePackageYAML("aws", "3.0.0", "Pulumi")))

	repo.AddFileVersion("themes/default/data/registry/packages/random.yaml",
		"r1", []byte(rmtesting.SamplePackageYAML("random", "4.0.0", "Pulumi")))
	repo.AddFileVersion("themes/default/data/registry/packages/random.yaml",
		"r2", []byte(rmtesting.SamplePackageYAML("random", "3.0.0", "Pulumi")))

	return repo
}

func TestDiscovererDiscoverAllPackages(t *testing.T) {
	repo := setupDiscoverTestRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	discoverer, err := NewDiscoverer(DiscoverConfig{Arch: arch, PublisherMapping: testPublishers})
	if err != nil {
		t.Fatalf("NewDiscoverer() error = %v", err)
	}

	specs, err := discoverer.Discover(DiscoverOptions{})
	if err != nil {
		t.Fatalf("Discover() error = %v", err)
	}

	if len(specs) != 6 {
		t.Errorf("Discover() returned %d specs, want 6 (4 aws + 2 random)", len(specs))
	}
}

func TestDiscovererDiscoverSpecificPackages(t *testing.T) {
	repo := setupDiscoverTestRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	discoverer, err := NewDiscoverer(DiscoverConfig{Arch: arch, PublisherMapping: testPublishers})
	if err != nil {
		t.Fatalf("NewDiscoverer() error = %v", err)
	}

	specs, err := discoverer.Discover(DiscoverOptions{
		Packages: []string{"aws"},
	})
	if err != nil {
		t.Fatalf("Discover() error = %v", err)
	}

	if len(specs) != 4 {
		t.Errorf("Discover() returned %d specs, want 4 aws versions", len(specs))
	}

	for _, spec := range specs {
		if spec.Name != "aws" {
			t.Errorf("Got spec for %q, expected only aws", spec.Name)
		}
	}
}

func TestDiscovererDiscoverWithVersionRange(t *testing.T) {
	repo := setupDiscoverTestRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	discoverer, err := NewDiscoverer(DiscoverConfig{Arch: arch, PublisherMapping: testPublishers})
	if err != nil {
		t.Fatalf("NewDiscoverer() error = %v", err)
	}

	specs, err := discoverer.Discover(DiscoverOptions{
		Packages:     []string{"aws"},
		VersionRange: ">=5.0.0",
	})
	if err != nil {
		t.Fatalf("Discover() error = %v", err)
	}

	if len(specs) != 2 {
		t.Errorf("Discover() returned %d specs, want 2 (5.0.0 and 6.0.0)", len(specs))
	}

	for _, spec := range specs {
		v := spec.Version
		if v != "5.0.0" && v != "6.0.0" {
			t.Errorf("Got version %q, expected 5.0.0 or 6.0.0", v)
		}
	}
}

func TestDiscovererDiscoverMinorCount(t *testing.T) {
	repo := setupDiscoverTestRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	discoverer, err := NewDiscoverer(DiscoverConfig{Arch: arch, PublisherMapping: testPublishers})
	if err != nil {
		t.Fatalf("NewDiscoverer() error = %v", err)
	}

	specs, err := discoverer.Discover(DiscoverOptions{
		Packages:   []string{"aws"},
		MinorCount: 1,
	})
	if err != nil {
		t.Fatalf("Discover() error = %v", err)
	}

	if len(specs) != 4 {
		t.Errorf("Discover() returned %d specs, want 4 (one per major)", len(specs))
	}
}

func TestDiscovererDiscoverMinorCountWithMajorLimit(t *testing.T) {
	repo := setupDiscoverTestRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	discoverer, err := NewDiscoverer(DiscoverConfig{Arch: arch, PublisherMapping: testPublishers})
	if err != nil {
		t.Fatalf("NewDiscoverer() error = %v", err)
	}

	specs, err := discoverer.Discover(DiscoverOptions{
		Packages:   []string{"aws"},
		MinorCount: 1,
		MajorCount: 2,
	})
	if err != nil {
		t.Fatalf("Discover() error = %v", err)
	}

	if len(specs) != 2 {
		t.Errorf("Discover() returned %d specs, want 2 (limited to 2 majors)", len(specs))
	}

	if specs[0].Version != "6.0.0" {
		t.Errorf("First spec version = %q, want %q", specs[0].Version, "6.0.0")
	}
	if specs[1].Version != "5.0.0" {
		t.Errorf("Second spec version = %q, want %q", specs[1].Version, "5.0.0")
	}
}

func TestDiscovererDiscoverMajorCountOnly(t *testing.T) {
	repo := setupDiscoverTestRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	discoverer, err := NewDiscoverer(DiscoverConfig{Arch: arch, PublisherMapping: testPublishers})
	if err != nil {
		t.Fatalf("NewDiscoverer() error = %v", err)
	}

	specs, err := discoverer.Discover(DiscoverOptions{
		Packages:   []string{"aws"},
		MajorCount: 2,
	})
	if err != nil {
		t.Fatalf("Discover() error = %v", err)
	}

	if len(specs) != 2 {
		t.Errorf("Discover() returned %d specs, want 2 (all versions from 2 majors)", len(specs))
	}

	for _, spec := range specs {
		if spec.Version != "6.0.0" && spec.Version != "5.0.0" {
			t.Errorf("Got version %q, expected 6.0.0 or 5.0.0", spec.Version)
		}
	}
}

func TestDiscovererDiscoverWithProgress(t *testing.T) {
	repo := setupDiscoverTestRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	discoverer, err := NewDiscoverer(DiscoverConfig{Arch: arch, PublisherMapping: testPublishers})
	if err != nil {
		t.Fatalf("NewDiscoverer() error = %v", err)
	}

	var progressCalls int
	var pkgNames []string
	progress := func(current, total int, pkgName string, specs []PackageSpec) {
		progressCalls++
		pkgNames = append(pkgNames, pkgName)
	}

	_, err = discoverer.DiscoverWithProgress(DiscoverOptions{}, progress)
	if err != nil {
		t.Fatalf("DiscoverWithProgress() error = %v", err)
	}

	if progressCalls != 2 {
		t.Errorf("Progress called %d times, want 2 (once per package)", progressCalls)
	}

	if len(pkgNames) != 2 {
		t.Errorf("Got %d package names, want 2", len(pkgNames))
	}
}

func TestDiscovererClose(t *testing.T) {
	repo := setupDiscoverTestRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	discoverer, err := NewDiscoverer(DiscoverConfig{Arch: arch, PublisherMapping: testPublishers})
	if err != nil {
		t.Fatalf("NewDiscoverer() error = %v", err)
	}

	if err := discoverer.Close(); err != nil {
		t.Errorf("Close() error = %v", err)
	}
}

func TestPublisherMappingResolve(t *testing.T) {
	mapping := PublisherMapping{
		"Pulumi":     "pulumi",
		"Paul Stack": "paul_stack",
	}

	tests := []struct {
		displayName string
		want        string
	}{
		{"Pulumi", "pulumi"},
		{"Paul Stack", "paul_stack"},
		{"Unknown", "Unknown"},
	}

	for _, tt := range tests {
		t.Run(tt.displayName, func(t *testing.T) {
			got := mapping.Resolve(tt.displayName)
			if got != tt.want {
				t.Errorf("Resolve(%q) = %q, want %q", tt.displayName, got, tt.want)
			}
		})
	}
}

func TestPublisherMappingResolveNil(t *testing.T) {
	var mapping PublisherMapping
	got := mapping.Resolve("Anything")
	if got != "Anything" {
		t.Errorf("nil mapping.Resolve() = %q, want %q", got, "Anything")
	}
}

func TestDiscovererPackageNotFound(t *testing.T) {
	repo := setupDiscoverTestRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	discoverer, err := NewDiscoverer(DiscoverConfig{Arch: arch, PublisherMapping: testPublishers})
	if err != nil {
		t.Fatalf("NewDiscoverer() error = %v", err)
	}

	specs, err := discoverer.Discover(DiscoverOptions{
		Packages: []string{"nonexistent"},
	})
	if err != nil {
		t.Fatalf("Discover() error = %v", err)
	}

	if len(specs) != 0 {
		t.Errorf("Discover() returned %d specs for nonexistent package, want 0", len(specs))
	}
}

func TestDiscovererInvalidVersionRange(t *testing.T) {
	repo := setupDiscoverTestRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	discoverer, err := NewDiscoverer(DiscoverConfig{Arch: arch, PublisherMapping: testPublishers})
	if err != nil {
		t.Fatalf("NewDiscoverer() error = %v", err)
	}

	specs, _ := discoverer.Discover(DiscoverOptions{
		Packages:     []string{"aws"},
		VersionRange: "invalid-range",
	})

	if len(specs) != 0 {
		t.Errorf("Discover() returned %d specs for invalid range, want 0", len(specs))
	}
}

func TestDiscovererResolveSpec(t *testing.T) {
	repo := setupDiscoverTestRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	discoverer, err := NewDiscoverer(DiscoverConfig{Arch: arch, PublisherMapping: testPublishers})
	if err != nil {
		t.Fatalf("NewDiscoverer() error = %v", err)
	}

	spec := PackageSpec{
		Source:    "pulumi",
		Publisher: "pulumi",
		Name:      "aws",
		Version:   "6.0.0",
	}

	resolved, err := discoverer.ResolveSpec(spec)
	if err != nil {
		t.Fatalf("ResolveSpec() error = %v", err)
	}

	if resolved.SchemaURL == "" {
		t.Error("ResolveSpec() did not set SchemaURL")
	}

	if resolved.PublishedAt == nil {
		t.Error("ResolveSpec() did not set PublishedAt")
	} else if *resolved.PublishedAt != 1700000000 {
		t.Errorf("ResolveSpec() PublishedAt = %d, want %d", *resolved.PublishedAt, 1700000000)
	}
}

func TestParseSpecsFromReaderNDJSON(t *testing.T) {
	input := `{"source":"pulumi","publisher":"pulumi","name":"aws","version":"6.0.0"}
{"source":"pulumi","publisher":"pulumi","name":"gcp","version":"7.0.0"}`

	specs, err := ParseSpecsFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("ParseSpecsFromReader() error = %v", err)
	}

	if len(specs) != 2 {
		t.Fatalf("len(specs) = %d, want 2", len(specs))
	}

	if specs[0].Name != "aws" {
		t.Errorf("specs[0].Name = %q, want %q", specs[0].Name, "aws")
	}
	if specs[1].Name != "gcp" {
		t.Errorf("specs[1].Name = %q, want %q", specs[1].Name, "gcp")
	}
}

func TestParseSpecsFromReaderJSONArray(t *testing.T) {
	input := `[{"source":"pulumi","publisher":"pulumi","name":"aws","version":"6.0.0"}]`

	specs, err := ParseSpecsFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("ParseSpecsFromReader() error = %v", err)
	}

	if len(specs) != 1 {
		t.Fatalf("len(specs) = %d, want 1", len(specs))
	}

	if specs[0].Name != "aws" {
		t.Errorf("specs[0].Name = %q, want %q", specs[0].Name, "aws")
	}
}

func TestParseSpecsFromReaderLineFormat(t *testing.T) {
	input := `pulumi/pulumi/aws@6.0.0
# comment
pulumi/pulumi/gcp@7.0.0`

	specs, err := ParseSpecsFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("ParseSpecsFromReader() error = %v", err)
	}

	if len(specs) != 2 {
		t.Fatalf("len(specs) = %d, want 2", len(specs))
	}

	if specs[0].Name != "aws" {
		t.Errorf("specs[0].Name = %q, want %q", specs[0].Name, "aws")
	}
	if specs[1].Name != "gcp" {
		t.Errorf("specs[1].Name = %q, want %q", specs[1].Name, "gcp")
	}
}

func TestParseSpecsFromReaderEmpty(t *testing.T) {
	specs, err := ParseSpecsFromReader(strings.NewReader(""))
	if err != nil {
		t.Fatalf("ParseSpecsFromReader() error = %v", err)
	}

	if specs != nil {
		t.Errorf("specs = %v, want nil", specs)
	}
}
