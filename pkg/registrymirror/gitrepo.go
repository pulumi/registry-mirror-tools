package registrymirror

type GitRepo interface {
	ListFiles(pattern string) ([]string, error)
	FileCommits(path string) ([]string, error)
	ReadFileAt(commit, path string) ([]byte, error)
	Close() error
}

func OpenGitRepo(path string) (GitRepo, error) {
	return OpenCLIGitRepo(path)
}
