package registrymirror

import (
	"bytes"
	"io"
	"net/http"
	"testing"

	rmtesting "github.com/pulumi/registry-mirror-tools/pkg/registrymirror/testing"
)

func TestAPIPublishedVersionsCache(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()

	httpClient.OnGet("/api/registry/packages/pulumi/pulumi/aws/versions", []byte(`{
		"packages": [
			{"version": "6.0.0"},
			{"version": "5.0.0"},
			{"version": "4.0.0"}
		],
		"continuationToken": null
	}`))

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	cache := NewAPIPublishedVersionsCache(api)

	spec := PackageSpec{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "5.0.0"}
	published, err := cache.IsPublished(spec)
	if err != nil {
		t.Fatalf("IsPublished() error = %v", err)
	}
	if !published {
		t.Error("IsPublished() = false, want true for 5.0.0")
	}

	spec.Version = "3.0.0"
	published, err = cache.IsPublished(spec)
	if err != nil {
		t.Fatalf("IsPublished() error = %v", err)
	}
	if published {
		t.Error("IsPublished() = true, want false for 3.0.0")
	}

	requests := httpClient.Requests()
	if len(requests) != 1 {
		t.Errorf("Expected 1 API call (cached), got %d", len(requests))
	}
}

func TestAPIPublishedVersionsCachePagination(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()

	callCount := 0
	httpClient.OnFunc("GET", "/api/registry/packages/pulumi/pulumi/aws/versions*", func(req *http.Request) *http.Response {
		callCount++
		token := req.URL.Query().Get("continuationToken")
		var body []byte
		if token == "" {
			body = []byte(`{"packages": [{"version": "3.0.0"}], "continuationToken": "page2"}`)
		} else if token == "page2" {
			body = []byte(`{"packages": [{"version": "2.0.0"}], "continuationToken": null}`)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(bytes.NewReader(body)),
			Header:     make(http.Header),
		}
	})

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)

	versions, err := api.ListPublishedVersions("pulumi", "pulumi", "aws")
	if err != nil {
		t.Fatalf("ListPublishedVersions() error = %v", err)
	}

	if len(versions) != 2 {
		t.Errorf("ListPublishedVersions() returned %d versions, want 2", len(versions))
	}

	if callCount != 2 {
		t.Errorf("Expected 2 API calls for pagination, got %d", callCount)
	}
}

func TestAPIPublishedVersionsCachePackageNotFound(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	httpClient.OnGetStatus("/api/registry/packages/pulumi/pulumi/nonexistent/versions", http.StatusNotFound, nil)

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	cache := NewAPIPublishedVersionsCache(api)

	spec := PackageSpec{Source: "pulumi", Publisher: "pulumi", Name: "nonexistent", Version: "1.0.0"}
	published, err := cache.IsPublished(spec)
	if err != nil {
		t.Fatalf("IsPublished() error = %v", err)
	}
	if published {
		t.Error("IsPublished() = true for nonexistent package")
	}
}

func TestNoopPublishedVersionsCache(t *testing.T) {
	cache := noopPublishedVersionsCache{}
	spec := PackageSpec{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "1.0.0"}

	published, err := cache.IsPublished(spec)
	if err != nil {
		t.Fatalf("IsPublished() error = %v", err)
	}
	if published {
		t.Error("noopPublishedVersionsCache.IsPublished() should always return false")
	}
}
