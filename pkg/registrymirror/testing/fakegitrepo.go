package testing

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// VersionedFile represents a file at a specific commit.
type VersionedFile struct {
	Commit  string
	Content []byte
}

// FakeGitRepo is an in-memory implementation of GitRepo for testing.
type FakeGitRepo struct {
	files   map[string][]byte          // path -> content at HEAD
	history map[string][]VersionedFile // path -> historical versions (newest first)
}

// NewFakeGitRepo creates a new fake git repository.
func NewFakeGitRepo() *FakeGitRepo {
	return &FakeGitRepo{
		files:   make(map[string][]byte),
		history: make(map[string][]VersionedFile),
	}
}

// AddFile adds a file at HEAD with the given content.
func (f *FakeGitRepo) AddFile(path string, content []byte) {
	f.files[path] = content
}

// AddFileVersion adds a historical version of a file.
// Versions should be added in chronological order (oldest first).
func (f *FakeGitRepo) AddFileVersion(path, commit string, content []byte) {
	f.history[path] = append([]VersionedFile{{Commit: commit, Content: content}}, f.history[path]...)
}

// ListFiles returns files matching a glob pattern at HEAD.
func (f *FakeGitRepo) ListFiles(pattern string) ([]string, error) {
	var matches []string
	for path := range f.files {
		matched, err := filepath.Match(pattern, path)
		if err != nil {
			return nil, err
		}
		if matched {
			matches = append(matches, path)
		}
		if !matched {
			matched, _ = doubleStarMatch(pattern, path)
			if matched {
				matches = append(matches, path)
			}
		}
	}
	sort.Strings(matches)
	return matches, nil
}

// FileCommits returns commit hashes that modified a file, newest first.
func (f *FakeGitRepo) FileCommits(path string) ([]string, error) {
	versions, ok := f.history[path]
	if !ok {
		return nil, nil
	}

	var commits []string
	for _, v := range versions {
		commits = append(commits, v.Commit)
	}
	return commits, nil
}

// ReadFileAt reads file content at a specific commit.
func (f *FakeGitRepo) ReadFileAt(commit, path string) ([]byte, error) {
	if commit == "HEAD" {
		content, ok := f.files[path]
		if !ok {
			return nil, fmt.Errorf("file not found: %s", path)
		}
		return content, nil
	}

	versions, ok := f.history[path]
	if !ok {
		return nil, fmt.Errorf("file not found in history: %s", path)
	}

	for _, v := range versions {
		if v.Commit == commit {
			return v.Content, nil
		}
	}

	return nil, fmt.Errorf("commit %s not found for %s", commit, path)
}

// Close releases any resources (no-op for fake).
func (f *FakeGitRepo) Close() error {
	return nil
}

func doubleStarMatch(pattern, path string) (bool, error) {
	if strings.Contains(pattern, "**") {
		patternParts := strings.Split(pattern, "**")
		if len(patternParts) == 2 {
			prefix := patternParts[0]
			suffix := patternParts[1]
			if strings.HasPrefix(path, prefix) && strings.HasSuffix(path, strings.TrimPrefix(suffix, "/")) {
				return true, nil
			}
		}
	}
	return false, nil
}
