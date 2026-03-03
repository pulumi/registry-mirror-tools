package registrymirror

import (
	"testing"

	rmtesting "github.com/pulumi/registry-mirror-tools/pkg/registrymirror/testing"
)

var testPublishers = PublisherMapping{
	"Pulumi":      "pulumi",
	"Pulumiverse": "pulumiverse",
}

func setupScopeTestRepo() *rmtesting.FakeGitRepo {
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

func TestScopeBuilderBuildAllPackages(t *testing.T) {
	repo := setupScopeTestRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	builder, err := NewScopeBuilder(ScopeConfig{Arch: arch, PublisherMapping: testPublishers})
	if err != nil {
		t.Fatalf("NewScopeBuilder() error = %v", err)
	}

	specs, err := builder.Build(ScopeOptions{})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}

	if len(specs) != 6 {
		t.Errorf("Build() returned %d specs, want 6 (4 aws + 2 random)", len(specs))
	}
}

func TestScopeBuilderBuildSpecificPackages(t *testing.T) {
	repo := setupScopeTestRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	builder, err := NewScopeBuilder(ScopeConfig{Arch: arch, PublisherMapping: testPublishers})
	if err != nil {
		t.Fatalf("NewScopeBuilder() error = %v", err)
	}

	specs, err := builder.Build(ScopeOptions{
		Packages: []string{"aws"},
	})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}

	if len(specs) != 4 {
		t.Errorf("Build() returned %d specs, want 4 aws versions", len(specs))
	}

	for _, spec := range specs {
		if spec.Name != "aws" {
			t.Errorf("Got spec for %q, expected only aws", spec.Name)
		}
	}
}

func TestScopeBuilderBuildWithVersionRange(t *testing.T) {
	repo := setupScopeTestRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	builder, err := NewScopeBuilder(ScopeConfig{Arch: arch, PublisherMapping: testPublishers})
	if err != nil {
		t.Fatalf("NewScopeBuilder() error = %v", err)
	}

	specs, err := builder.Build(ScopeOptions{
		Packages:     []string{"aws"},
		VersionRange: ">=5.0.0",
	})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}

	if len(specs) != 2 {
		t.Errorf("Build() returned %d specs, want 2 (5.0.0 and 6.0.0)", len(specs))
	}

	for _, spec := range specs {
		v := spec.Version
		if v != "5.0.0" && v != "6.0.0" {
			t.Errorf("Got version %q, expected 5.0.0 or 6.0.0", v)
		}
	}
}

func TestScopeBuilderBuildMinorCount(t *testing.T) {
	repo := setupScopeTestRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	builder, err := NewScopeBuilder(ScopeConfig{Arch: arch, PublisherMapping: testPublishers})
	if err != nil {
		t.Fatalf("NewScopeBuilder() error = %v", err)
	}

	specs, err := builder.Build(ScopeOptions{
		Packages:   []string{"aws"},
		MinorCount: 1,
	})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}

	if len(specs) != 4 {
		t.Errorf("Build() returned %d specs, want 4 (one per major)", len(specs))
	}
}

func TestScopeBuilderBuildMinorCountWithMajorLimit(t *testing.T) {
	repo := setupScopeTestRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	builder, err := NewScopeBuilder(ScopeConfig{Arch: arch, PublisherMapping: testPublishers})
	if err != nil {
		t.Fatalf("NewScopeBuilder() error = %v", err)
	}

	specs, err := builder.Build(ScopeOptions{
		Packages:   []string{"aws"},
		MinorCount: 1,
		MajorCount: 2,
	})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}

	if len(specs) != 2 {
		t.Errorf("Build() returned %d specs, want 2 (limited to 2 majors)", len(specs))
	}

	if specs[0].Version != "6.0.0" {
		t.Errorf("First spec version = %q, want %q", specs[0].Version, "6.0.0")
	}
	if specs[1].Version != "5.0.0" {
		t.Errorf("Second spec version = %q, want %q", specs[1].Version, "5.0.0")
	}
}

func TestScopeBuilderBuildMajorCountOnly(t *testing.T) {
	repo := setupScopeTestRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	builder, err := NewScopeBuilder(ScopeConfig{Arch: arch, PublisherMapping: testPublishers})
	if err != nil {
		t.Fatalf("NewScopeBuilder() error = %v", err)
	}

	specs, err := builder.Build(ScopeOptions{
		Packages:   []string{"aws"},
		MajorCount: 2,
	})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}

	if len(specs) != 2 {
		t.Errorf("Build() returned %d specs, want 2 (all versions from 2 majors)", len(specs))
	}

	for _, spec := range specs {
		if spec.Version != "6.0.0" && spec.Version != "5.0.0" {
			t.Errorf("Got version %q, expected 6.0.0 or 5.0.0", spec.Version)
		}
	}
}

func TestScopeBuilderBuildWithProgress(t *testing.T) {
	repo := setupScopeTestRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	builder, err := NewScopeBuilder(ScopeConfig{Arch: arch, PublisherMapping: testPublishers})
	if err != nil {
		t.Fatalf("NewScopeBuilder() error = %v", err)
	}

	var progressCalls int
	var pkgNames []string
	progress := func(current, total int, pkgName string, specs []PackageSpec) {
		progressCalls++
		pkgNames = append(pkgNames, pkgName)
	}

	_, err = builder.BuildWithProgress(ScopeOptions{}, progress)
	if err != nil {
		t.Fatalf("BuildWithProgress() error = %v", err)
	}

	if progressCalls != 2 {
		t.Errorf("Progress called %d times, want 2 (once per package)", progressCalls)
	}

	if len(pkgNames) != 2 {
		t.Errorf("Got %d package names, want 2", len(pkgNames))
	}
}

func TestScopeBuilderClose(t *testing.T) {
	repo := setupScopeTestRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	builder, err := NewScopeBuilder(ScopeConfig{Arch: arch, PublisherMapping: testPublishers})
	if err != nil {
		t.Fatalf("NewScopeBuilder() error = %v", err)
	}

	if err := builder.Close(); err != nil {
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

func TestScopeBuilderPackageNotFound(t *testing.T) {
	repo := setupScopeTestRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	builder, err := NewScopeBuilder(ScopeConfig{Arch: arch, PublisherMapping: testPublishers})
	if err != nil {
		t.Fatalf("NewScopeBuilder() error = %v", err)
	}

	specs, err := builder.Build(ScopeOptions{
		Packages: []string{"nonexistent"},
	})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}

	if len(specs) != 0 {
		t.Errorf("Build() returned %d specs for nonexistent package, want 0", len(specs))
	}
}

func TestScopeBuilderInvalidVersionRange(t *testing.T) {
	repo := setupScopeTestRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	builder, err := NewScopeBuilder(ScopeConfig{Arch: arch, PublisherMapping: testPublishers})
	if err != nil {
		t.Fatalf("NewScopeBuilder() error = %v", err)
	}

	specs, _ := builder.Build(ScopeOptions{
		Packages:     []string{"aws"},
		VersionRange: "invalid-range",
	})

	if len(specs) != 0 {
		t.Errorf("Build() returned %d specs for invalid range, want 0", len(specs))
	}
}
