package registrymirror

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func commitFile(t *testing.T, dir, path, content, message string) string {
	t.Helper()
	full := filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", path)
	gitIn(t, dir, "commit", "-q", "-m", message)
	return gitIn(t, dir, "rev-parse", "--short", "HEAD")
}

func TestCLIGitRepoFileCommitsOnlySearchesCheckedOutHistory(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "master")
	const yamlPath = "themes/default/data/registry/packages/example.yaml"

	first := commitFile(t, dir, yamlPath, "version: v1.0.0\n", "v1.0.0")

	gitIn(t, dir, "checkout", "-q", "-b", "example/publish-metadata")
	other := commitFile(t, dir, yamlPath, "version: v1.1.0\n", "v1.1.0 on another branch")
	gitIn(t, dir, "tag", "v1.1.0-tag")

	gitIn(t, dir, "checkout", "-q", "master")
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
