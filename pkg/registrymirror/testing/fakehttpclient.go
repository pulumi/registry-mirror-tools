package testing

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"sync"
)

// RouteHandler processes an HTTP request and returns a response.
type RouteHandler func(req *http.Request) *http.Response

// FakeHTTPClient is a route-based fake HTTP client for testing.
type FakeHTTPClient struct {
	mu       sync.RWMutex
	routes   map[string]RouteHandler
	requests []*http.Request
}

// NewFakeHTTPClient creates a new fake HTTP client.
func NewFakeHTTPClient() *FakeHTTPClient {
	return &FakeHTTPClient{
		routes:   make(map[string]RouteHandler),
		requests: make([]*http.Request, 0),
	}
}

// Do executes the request against registered routes.
func (f *FakeHTTPClient) Do(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req)
	f.mu.Unlock()

	if handler := f.route(req); handler != nil {
		return handler(req), nil
	}

	return &http.Response{
		StatusCode: http.StatusNotFound,
		Body:       io.NopCloser(strings.NewReader("not found")),
		Header:     make(http.Header),
	}, nil
}

// route returns the handler for req without holding the lock while it runs, so a slow handler does not block other requests.
func (f *FakeHTTPClient) route(req *http.Request) RouteHandler {
	f.mu.RLock()
	defer f.mu.RUnlock()

	key := req.Method + " " + req.URL.Path
	if handler, ok := f.routes[key]; ok {
		return handler
	}

	for pattern, handler := range f.routes {
		if matchRoute(pattern, req.Method, req.URL.Path) {
			return handler
		}
	}
	return nil
}

// OnGet registers a handler for GET requests to the given path.
func (f *FakeHTTPClient) OnGet(path string, body []byte) {
	f.On("GET", path, http.StatusOK, body)
}

// OnGetStatus registers a handler that returns a specific status code.
func (f *FakeHTTPClient) OnGetStatus(path string, status int, body []byte) {
	f.On("GET", path, status, body)
}

// OnPost registers a handler for POST requests to the given path.
func (f *FakeHTTPClient) OnPost(path string, status int, body []byte) {
	f.On("POST", path, status, body)
}

// OnPut registers a handler for PUT requests to the given path.
func (f *FakeHTTPClient) OnPut(path string, status int, body []byte) {
	f.On("PUT", path, status, body)
}

// On registers a handler for the given method and path.
func (f *FakeHTTPClient) On(method, path string, status int, body []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()

	key := method + " " + path
	f.routes[key] = func(req *http.Request) *http.Response {
		return &http.Response{
			StatusCode: status,
			Body:       io.NopCloser(bytes.NewReader(body)),
			Header:     make(http.Header),
		}
	}
}

// OnFunc registers a custom handler function.
func (f *FakeHTTPClient) OnFunc(method, path string, handler RouteHandler) {
	f.mu.Lock()
	defer f.mu.Unlock()

	key := method + " " + path
	f.routes[key] = handler
}

// Requests returns all requests made to this client.
func (f *FakeHTTPClient) Requests() []*http.Request {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return append([]*http.Request{}, f.requests...)
}

// Reset clears all routes and recorded requests.
func (f *FakeHTTPClient) Reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.routes = make(map[string]RouteHandler)
	f.requests = make([]*http.Request, 0)
}

func matchRoute(pattern, method, path string) bool {
	parts := strings.SplitN(pattern, " ", 2)
	if len(parts) != 2 {
		return false
	}
	if parts[0] != method {
		return false
	}

	patternPath := parts[1]
	if strings.HasSuffix(patternPath, "*") {
		prefix := strings.TrimSuffix(patternPath, "*")
		return strings.HasPrefix(path, prefix)
	}

	return patternPath == path
}
