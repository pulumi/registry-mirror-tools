package registrymirror

// GitRepo provides git operations for archaeology.
// The interface allows for alternative implementations in tests.
type GitRepo interface {
	// ListFiles returns files matching a glob pattern at HEAD.
	// Note: This only includes files that exist in the current commit,
	// not files that were removed at some point in history.
	ListFiles(pattern string) ([]string, error)

	// FileCommits returns commit hashes that modified a file, newest first.
	FileCommits(path string) ([]string, error)

	// ReadFileAt reads file content at a specific commit.
	ReadFileAt(commit, path string) ([]byte, error)

	// Close releases any resources held by the repo.
	Close() error
}

// OpenGitRepo opens a git repository at the given path.
// Requires git CLI to be installed.
func OpenGitRepo(path string) (GitRepo, error) {
	return OpenCLIGitRepo(path)
}
