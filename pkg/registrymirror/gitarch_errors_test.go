package registrymirror

import (
	"errors"
	"strings"
	"testing"
)

const aws6 = "version: 6.0.0\nname: aws\n"

func TestGitArchaeologist_FindVersionCommit_SkipsUnusableCommits(t *testing.T) {
	arch := NewGitArchaeologistWithRepo(failingRepo{
		commits: []string{"unreadable", "garbage", "match"},
		files: map[string]string{
			"garbage:themes/default/data/registry/packages/aws.yaml": "version: [",
			"match:themes/default/data/registry/packages/aws.yaml":   aws6,
		},
	})

	commit, err := arch.FindVersionCommit("aws", "v6.0.0")
	if err != nil || commit != "match" {
		t.Errorf("got %q, %v, want the readable matching commit", commit, err)
	}

	if _, err := arch.FindVersionCommit("aws", "9.9.9"); err == nil || !strings.Contains(err.Error(), "version 9.9.9 not found") {
		t.Errorf("error = %v", err)
	}
}

func TestGitArchaeologist_FindVersionCommit_HistoryError(t *testing.T) {
	arch := NewGitArchaeologistWithRepo(failingRepo{commitsErr: errors.New("git failed")})

	if _, err := arch.FindVersionCommit("aws", "1.0.0"); err == nil || !strings.Contains(err.Error(), "failed to get commits for aws: git failed") {
		t.Errorf("error = %v", err)
	}
}

func TestGitArchaeologist_GetPackageAtCommit_InvalidYAML(t *testing.T) {
	arch := NewGitArchaeologistWithRepo(failingRepo{files: map[string]string{
		"c1:themes/default/data/registry/packages/aws.yaml": "version: [",
	}})

	if _, err := arch.GetPackageAtCommit("c1", "aws"); err == nil || !strings.Contains(err.Error(), "failed to parse YAML for aws at commit c1") {
		t.Errorf("error = %v", err)
	}
}

func TestGitArchaeologist_GetInstallConfigAtCommit(t *testing.T) {
	arch := NewGitArchaeologistWithRepo(failingRepo{files: map[string]string{
		"c1:themes/default/content/registry/packages/aws/installation-configuration.md": "# Install",
	}})

	if got, err := arch.GetInstallConfigAtCommit("c1", "aws"); err != nil || got != "# Install" {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := arch.GetInstallConfigAtCommit("c1", "gcp"); err == nil {
		t.Error("expected an error for a missing file")
	}
	if _, err := (&GitArchaeologist{}).GetInstallConfigAtCommit("c1", "aws"); err == nil || !strings.Contains(err.Error(), "repository not initialized") {
		t.Errorf("nil repo error = %v", err)
	}
}

func TestGitArchaeologist_ListAllPackages_Error(t *testing.T) {
	arch := NewGitArchaeologistWithRepo(failingRepo{listErr: errors.New("ls-files failed")})

	if _, err := arch.ListAllPackages(); err == nil || !strings.Contains(err.Error(), "failed to list packages") {
		t.Errorf("error = %v", err)
	}
}

func TestGitArchaeologist_ListVersionHistory_SkipsUnusableCommitsAndDeduplicates(t *testing.T) {
	arch := NewGitArchaeologistWithRepo(failingRepo{
		commits: []string{"unreadable", "garbage", "a", "b", "c"},
		files: map[string]string{
			"garbage:themes/default/data/registry/packages/aws.yaml": "version: [",
			"a:themes/default/data/registry/packages/aws.yaml":       "version: v6.0.0\n",
			"b:themes/default/data/registry/packages/aws.yaml":       "version: 6.0.0\n",
			"c:themes/default/data/registry/packages/aws.yaml":       "version: 5.0.0\n",
		},
	})

	versions, err := arch.ListVersionHistory("aws")
	if err != nil || len(versions) != 2 || versions[0] != "6.0.0" || versions[1] != "5.0.0" {
		t.Errorf("got %v, %v, want 6.0.0 and 5.0.0 once each", versions, err)
	}

	if _, err := NewGitArchaeologistWithRepo(failingRepo{commitsErr: errors.New("boom")}).ListVersionHistory("aws"); err == nil {
		t.Error("expected the history error")
	}
}
