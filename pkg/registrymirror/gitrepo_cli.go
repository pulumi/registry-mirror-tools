package registrymirror

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
)

// CLIGitRepo implements GitRepo using the git CLI.
type CLIGitRepo struct {
	path string
}

// OpenCLIGitRepo opens a repository using the git CLI.
func OpenCLIGitRepo(path string) (*CLIGitRepo, error) {
	cmd := exec.Command("git", "-C", path, "rev-parse", "--git-dir")
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("not a git repository: %s", path)
	}
	return &CLIGitRepo{path: path}, nil
}

func (g *CLIGitRepo) ListFiles(pattern string) ([]string, error) {
	cmd := exec.Command("git", "-C", g.path, "ls-files", pattern)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &bytes.Buffer{}

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git ls-files failed: %w", err)
	}

	var files []string
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if line != "" {
			files = append(files, line)
		}
	}
	return files, nil
}

func (g *CLIGitRepo) FileCommits(path string) ([]string, error) {
	cmd := exec.Command("git", "-C", g.path, "log", "--oneline", "--follow", "--", path)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &bytes.Buffer{}

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git log failed: %w", err)
	}

	var commits []string
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, " ", 2)
		if len(parts) > 0 {
			commits = append(commits, parts[0])
		}
	}
	return commits, nil
}

func (g *CLIGitRepo) ReadFileAt(commit, path string) ([]byte, error) {
	cmd := exec.Command("git", "-C", g.path, "show", commit+":"+path)
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git show failed: %s", stderr.String())
	}

	return out.Bytes(), nil
}

func (g *CLIGitRepo) Close() error {
	return nil
}
