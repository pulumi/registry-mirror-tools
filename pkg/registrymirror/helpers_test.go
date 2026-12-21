package registrymirror

import (
	"io"
	"net/http"
	"strings"
)

type failingHTTPClient struct{ err error }

func (f failingHTTPClient) Do(*http.Request) (*http.Response, error) { return nil, f.err }

func response(status int, body string, headers map[string]string) *http.Response {
	h := make(http.Header)
	for k, v := range headers {
		h.Set(k, v)
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: h}
}

type failingRepo struct {
	listErr, commitsErr, readErr error
	commits                      []string
	files                        map[string]string
}

func (f failingRepo) ListFiles(string) ([]string, error) { return nil, f.listErr }

func (f failingRepo) FileCommits(string) ([]string, error) { return f.commits, f.commitsErr }

func (f failingRepo) ReadFileAt(commit, path string) ([]byte, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}
	if content, ok := f.files[commit+":"+path]; ok {
		return []byte(content), nil
	}
	return nil, io.ErrUnexpectedEOF
}

func (f failingRepo) Close() error { return nil }
