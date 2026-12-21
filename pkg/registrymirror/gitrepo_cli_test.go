package registrymirror

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	gitOutput(t, dir, args...)
}

func gitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeAndCommit(t *testing.T, dir, path, content, message string) {
	t.Helper()
	full := filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", path)
	runGit(t, dir, "commit", "--message", message)
}

func newGitFixture(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	runGit(t, dir, "init", "--quiet")
	writeAndCommit(t, dir, "data/aws.yaml", "version: 1.0.0\n", "first")
	writeAndCommit(t, dir, "data/aws.yaml", "version: 2.0.0\n", "second")
	writeAndCommit(t, dir, "data/gcp.yaml", "version: 1.0.0\n", "third")
	return dir
}

func TestOpenCLIGitRepo_RejectsNonRepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}

	_, err := OpenCLIGitRepo(t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "not a git repository") {
		t.Fatalf("error = %v, want not a git repository", err)
	}
}

func TestOpenGitRepo_OpensRepository(t *testing.T) {
	repo, err := OpenGitRepo(newGitFixture(t))
	if err != nil {
		t.Fatalf("OpenGitRepo() error = %v", err)
	}
	if err := repo.Close(); err != nil {
		t.Errorf("Close() error = %v", err)
	}
}

func TestCLIGitRepo_ListFiles(t *testing.T) {
	repo, err := OpenCLIGitRepo(newGitFixture(t))
	if err != nil {
		t.Fatal(err)
	}

	files, err := repo.ListFiles("data/*.yaml")
	if err != nil {
		t.Fatalf("ListFiles() error = %v", err)
	}
	if len(files) != 2 || files[0] != "data/aws.yaml" || files[1] != "data/gcp.yaml" {
		t.Errorf("files = %v, want aws and gcp", files)
	}

	none, err := repo.ListFiles("nothing/*")
	if err != nil || len(none) != 0 {
		t.Errorf("ListFiles(no match) = %v, %v, want empty", none, err)
	}
}

func TestCLIGitRepo_FileCommitsAndReadFileAt(t *testing.T) {
	repo, err := OpenCLIGitRepo(newGitFixture(t))
	if err != nil {
		t.Fatal(err)
	}

	commits, err := repo.FileCommits("data/aws.yaml")
	if err != nil {
		t.Fatalf("FileCommits() error = %v", err)
	}
	if len(commits) != 2 {
		t.Fatalf("commits = %v, want 2", commits)
	}

	newest, err := repo.ReadFileAt(commits[0], "data/aws.yaml")
	if err != nil || string(newest) != "version: 2.0.0\n" {
		t.Errorf("newest = %q, %v", newest, err)
	}
	oldest, err := repo.ReadFileAt(commits[1], "data/aws.yaml")
	if err != nil || string(oldest) != "version: 1.0.0\n" {
		t.Errorf("oldest = %q, %v", oldest, err)
	}

	if _, err := repo.ReadFileAt(commits[0], "data/missing.yaml"); err == nil || !strings.Contains(err.Error(), "git show failed") {
		t.Errorf("error = %v, want git show failed", err)
	}
}

func TestCLIGitRepo_CommandFailuresAreReported(t *testing.T) {
	dir := newGitFixture(t)
	repo, err := OpenCLIGitRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, ".git")); err != nil {
		t.Fatal(err)
	}

	if _, err := repo.ListFiles("*"); err == nil || !strings.Contains(err.Error(), "git ls-files failed") {
		t.Errorf("ListFiles error = %v", err)
	}
	if _, err := repo.FileCommits("data/aws.yaml"); err == nil || !strings.Contains(err.Error(), "git log failed") {
		t.Errorf("FileCommits error = %v", err)
	}
}

func TestCLIGitRepo_Close(t *testing.T) {
	repo, err := OpenCLIGitRepo(newGitFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Errorf("Close() error = %v", err)
	}
}

func TestNewGitArchaeologistWithError(t *testing.T) {
	if _, err := NewGitArchaeologistWithError(t.TempDir()); err == nil {
		t.Error("expected an error for a directory that is not a repository")
	}

	arch, err := NewGitArchaeologistWithError(newGitFixture(t))
	if err != nil || arch == nil {
		t.Fatalf("NewGitArchaeologistWithError() = %v, %v", arch, err)
	}
	if err := arch.Close(); err != nil {
		t.Errorf("Close() error = %v", err)
	}
}

func commitFile(t *testing.T, dir, path, content, message string) string {
	t.Helper()
	writeAndCommit(t, dir, path, content, message)
	return gitOutput(t, dir, "rev-parse", "--short", "HEAD")
}

func TestCLIGitRepoFileCommitsOnlySearchesCheckedOutHistory(t *testing.T) {
	dir := t.TempDir()
	runGit(t, dir, "init", "-q", "-b", "master")
	const yamlPath = "themes/default/data/registry/packages/example.yaml"

	first := commitFile(t, dir, yamlPath, "version: v1.0.0\n", "v1.0.0")

	runGit(t, dir, "checkout", "-q", "-b", "example/publish-metadata")
	other := commitFile(t, dir, yamlPath, "version: v1.1.0\n", "v1.1.0 on another branch")
	runGit(t, dir, "tag", "v1.1.0-tag")

	runGit(t, dir, "checkout", "-q", "master")
	second := commitFile(t, dir, yamlPath, "version: v2.0.0\n", "v2.0.0")

	repo, err := OpenCLIGitRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	commits, err := repo.FileCommits(yamlPath)
	if err != nil {
		t.Fatal(err)
	}

	want := []string{second, first}
	if strings.Join(commits, ",") != strings.Join(want, ",") {
		t.Fatalf("FileCommits = %v, want %v (commit %s is only on another branch)", commits, want, other)
	}
}
