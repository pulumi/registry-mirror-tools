package registrymirror

import (
	"testing"

	rmtesting "github.com/pulumi/registry-mirror-tools/pkg/registrymirror/testing"
)

func setupFakeRepo() *rmtesting.FakeGitRepo {
	repo := rmtesting.NewFakeGitRepo()

	repo.AddFile("themes/default/data/registry/packages/aws.yaml",
		[]byte(rmtesting.SamplePackageYAML("aws", "6.0.0", "Pulumi")))
	repo.AddFile("themes/default/data/registry/packages/random.yaml",
		[]byte(rmtesting.SamplePackageYAML("random", "4.0.0", "Pulumi")))
	repo.AddFile("themes/default/content/registry/packages/aws/_index.md",
		[]byte(rmtesting.SampleDocs("aws")))

	repo.AddFileVersion("themes/default/data/registry/packages/aws.yaml",
		"abc123", []byte(rmtesting.SamplePackageYAML("aws", "6.0.0", "Pulumi")))
	repo.AddFileVersion("themes/default/data/registry/packages/aws.yaml",
		"def456", []byte(rmtesting.SamplePackageYAML("aws", "5.0.0", "Pulumi")))
	repo.AddFileVersion("themes/default/data/registry/packages/aws.yaml",
		"ghi789", []byte(rmtesting.SamplePackageYAML("aws", "4.0.0", "Pulumi")))

	repo.AddFileVersion("themes/default/content/registry/packages/aws/_index.md",
		"abc123", []byte(rmtesting.SampleDocs("aws")))
	repo.AddFileVersion("themes/default/content/registry/packages/aws/_index.md",
		"def456", []byte(rmtesting.SampleDocs("aws")))

	return repo
}

func TestGitArchaeologistFindVersionCommit(t *testing.T) {
	repo := setupFakeRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	tests := []struct {
		name    string
		pkg     string
		version string
		want    string
		wantErr bool
	}{
		{
			name:    "find latest version",
			pkg:     "aws",
			version: "6.0.0",
			want:    "abc123",
		},
		{
			name:    "find older version",
			pkg:     "aws",
			version: "5.0.0",
			want:    "def456",
		},
		{
			name:    "find oldest version",
			pkg:     "aws",
			version: "4.0.0",
			want:    "ghi789",
		},
		{
			name:    "version with v prefix",
			pkg:     "aws",
			version: "v5.0.0",
			want:    "def456",
		},
		{
			name:    "version not found",
			pkg:     "aws",
			version: "1.0.0",
			wantErr: true,
		},
		{
			name:    "package not found",
			pkg:     "nonexistent",
			version: "1.0.0",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := arch.FindVersionCommit(tt.pkg, tt.version)
			if (err != nil) != tt.wantErr {
				t.Errorf("FindVersionCommit() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && got != tt.want {
				t.Errorf("FindVersionCommit() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestGitArchaeologistGetPackageAtCommit(t *testing.T) {
	repo := setupFakeRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	pkg, err := arch.GetPackageAtCommit("def456", "aws")
	if err != nil {
		t.Fatalf("GetPackageAtCommit() error = %v", err)
	}

	if pkg.Name != "aws" {
		t.Errorf("pkg.Name = %q, want %q", pkg.Name, "aws")
	}
	if pkg.Version != "5.0.0" {
		t.Errorf("pkg.Version = %q, want %q", pkg.Version, "5.0.0")
	}
	if pkg.Publisher != "Pulumi" {
		t.Errorf("pkg.Publisher = %q, want %q", pkg.Publisher, "Pulumi")
	}
}

func TestGitArchaeologistGetPackageAtCommitNotFound(t *testing.T) {
	repo := setupFakeRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	_, err := arch.GetPackageAtCommit("nonexistent", "aws")
	if err == nil {
		t.Error("GetPackageAtCommit() expected error for nonexistent commit")
	}
}

func TestGitArchaeologistGetCurrentPackage(t *testing.T) {
	repo := setupFakeRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	pkg, err := arch.GetCurrentPackage("aws")
	if err != nil {
		t.Fatalf("GetCurrentPackage() error = %v", err)
	}

	if pkg.Version != "6.0.0" {
		t.Errorf("pkg.Version = %q, want %q", pkg.Version, "6.0.0")
	}
}

func TestGitArchaeologistListAllPackages(t *testing.T) {
	repo := setupFakeRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	packages, err := arch.ListAllPackages()
	if err != nil {
		t.Fatalf("ListAllPackages() error = %v", err)
	}

	if len(packages) != 2 {
		t.Errorf("ListAllPackages() returned %d packages, want 2", len(packages))
	}

	found := make(map[string]bool)
	for _, p := range packages {
		found[p] = true
	}

	if !found["aws"] {
		t.Error("ListAllPackages() missing 'aws'")
	}
	if !found["random"] {
		t.Error("ListAllPackages() missing 'random'")
	}
}

func TestGitArchaeologistListVersionHistory(t *testing.T) {
	repo := setupFakeRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	versions, err := arch.ListVersionHistory("aws")
	if err != nil {
		t.Fatalf("ListVersionHistory() error = %v", err)
	}

	if len(versions) != 3 {
		t.Errorf("ListVersionHistory() returned %d versions, want 3", len(versions))
	}

	expected := map[string]bool{"6.0.0": true, "5.0.0": true, "4.0.0": true}
	for _, v := range versions {
		if !expected[v] {
			t.Errorf("ListVersionHistory() unexpected version %q", v)
		}
	}
}

func TestGitArchaeologistGetDocsAtCommit(t *testing.T) {
	repo := setupFakeRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	docs, err := arch.GetDocsAtCommit("abc123", "aws")
	if err != nil {
		t.Fatalf("GetDocsAtCommit() error = %v", err)
	}

	if docs == "" {
		t.Error("GetDocsAtCommit() returned empty docs")
	}
}

func TestGitArchaeologistGetDocsAtCommitNotFound(t *testing.T) {
	repo := setupFakeRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	_, err := arch.GetDocsAtCommit("abc123", "random")
	if err == nil {
		t.Error("GetDocsAtCommit() expected error for missing docs")
	}
}

func TestGitArchaeologistNilRepo(t *testing.T) {
	arch := &GitArchaeologist{repo: nil}

	if _, err := arch.FindVersionCommit("aws", "1.0.0"); err == nil {
		t.Error("FindVersionCommit() with nil repo should error")
	}

	if _, err := arch.GetPackageAtCommit("abc", "aws"); err == nil {
		t.Error("GetPackageAtCommit() with nil repo should error")
	}

	if _, err := arch.ListAllPackages(); err == nil {
		t.Error("ListAllPackages() with nil repo should error")
	}

	if _, err := arch.ListVersionHistory("aws"); err == nil {
		t.Error("ListVersionHistory() with nil repo should error")
	}

	if _, err := arch.GetDocsAtCommit("abc", "aws"); err == nil {
		t.Error("GetDocsAtCommit() with nil repo should error")
	}
}

func TestGitArchaeologistClose(t *testing.T) {
	repo := setupFakeRepo()
	arch := NewGitArchaeologistWithRepo(repo)

	if err := arch.Close(); err != nil {
		t.Errorf("Close() error = %v", err)
	}

	nilArch := &GitArchaeologist{repo: nil}
	if err := nilArch.Close(); err != nil {
		t.Errorf("Close() with nil repo error = %v", err)
	}
}
