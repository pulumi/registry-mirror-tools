package registrymirror

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	rmtesting "github.com/pulumi/registry-mirror-tools/pkg/registrymirror/testing"
)

func fetcherWith(handler func(req *http.Request) *http.Response) (*Fetcher, *rmtesting.FakeHTTPClient) {
	client := rmtesting.NewFakeHTTPClient()
	client.OnFunc("GET", "/file", handler)
	client.OnFunc("HEAD", "/file", handler)
	return NewFetcherWithClient(client, "explicit-token"), client
}

func TestFetcher_FetchStatuses(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		headers map[string]string
		wantErr string
	}{
		{"ok", http.StatusOK, "content", nil, ""},
		{"not found hints at the token", http.StatusNotFound, "", nil, "check GITHUB_TOKEN is set and valid"},
		{"rate limited reports the window", http.StatusTooManyRequests, "", map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": "1700000000"}, "rate limited: remaining=0 reset=1700000000"},
		{"forbidden includes the body", http.StatusForbidden, "bad credentials", nil, "forbidden (bad token or no access): bad credentials"},
		{"other statuses include the body", http.StatusBadGateway, "oops", nil, "unexpected status 502"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, _ := fetcherWith(func(*http.Request) *http.Response { return response(tt.status, tt.body, tt.headers) })

			got, err := f.FetchDocs("https://raw.githubusercontent.com/file")
			if tt.wantErr == "" {
				if err != nil || got != "content" {
					t.Fatalf("got %q, %v", got, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestFetcher_FetchErrors(t *testing.T) {
	failing := NewFetcherWithClient(failingHTTPClient{err: errors.New("dns failure")}, "")
	if _, err := failing.FetchDocs("https://raw.githubusercontent.com/file"); err == nil || !strings.Contains(err.Error(), "request failed: dns failure") {
		t.Errorf("transport error = %v", err)
	}
	if _, err := failing.Head("https://raw.githubusercontent.com/file"); err == nil || !strings.Contains(err.Error(), "request failed: dns failure") {
		t.Errorf("head transport error = %v", err)
	}

	if _, err := failing.FetchDocs("://bad"); err == nil {
		t.Error("expected an error for an unparsable URL")
	}
	if _, err := failing.Head("://bad"); err == nil {
		t.Error("expected an error for an unparsable URL on HEAD")
	}
}

func TestFetcher_Head(t *testing.T) {
	statusHandler := func(status int, headers map[string]string) func(*http.Request) *http.Response {
		return func(*http.Request) *http.Response { return response(status, "", headers) }
	}

	t.Run("exists", func(t *testing.T) {
		f, _ := fetcherWith(statusHandler(http.StatusOK, nil))
		if ok, err := f.Head("https://raw.githubusercontent.com/file"); !ok || err != nil {
			t.Errorf("got %v, %v", ok, err)
		}
	})

	t.Run("missing", func(t *testing.T) {
		f, _ := fetcherWith(statusHandler(http.StatusNotFound, nil))
		if ok, err := f.Head("https://raw.githubusercontent.com/file"); ok || err != nil {
			t.Errorf("got %v, %v", ok, err)
		}
	})

	t.Run("rate limit uses the reset header", func(t *testing.T) {
		f, _ := fetcherWith(statusHandler(http.StatusTooManyRequests, map[string]string{"X-RateLimit-Reset": "1700000000"}))
		_, err := f.Head("https://raw.githubusercontent.com/file")

		var rle *RateLimitError
		if !errors.As(err, &rle) || rle.ResetTime.Unix() != 1700000000 {
			t.Fatalf("error = %v, want a RateLimitError resetting at 1700000000", err)
		}
		if !strings.Contains(rle.Error(), "rate limited until 2023-11-14T22:13:20Z") && !strings.HasPrefix(rle.Error(), "rate limited until ") {
			t.Errorf("Error() = %q", rle.Error())
		}
	})

	t.Run("forbidden without a reset header waits a minute", func(t *testing.T) {
		f, _ := fetcherWith(statusHandler(http.StatusForbidden, nil))
		before := time.Now()
		_, err := f.Head("https://raw.githubusercontent.com/file")

		var rle *RateLimitError
		if !errors.As(err, &rle) {
			t.Fatalf("error = %v, want a RateLimitError", err)
		}
		if wait := rle.ResetTime.Sub(before); wait < 59*time.Second || wait > 62*time.Second {
			t.Errorf("reset in %v, want about 60s", wait)
		}
	})

	t.Run("garbage reset header falls back to a minute", func(t *testing.T) {
		f, _ := fetcherWith(statusHandler(http.StatusTooManyRequests, map[string]string{"X-RateLimit-Reset": "soon"}))
		_, err := f.Head("https://raw.githubusercontent.com/file")

		var rle *RateLimitError
		if !errors.As(err, &rle) || time.Until(rle.ResetTime) < 50*time.Second {
			t.Fatalf("error = %v, want a RateLimitError about a minute out", err)
		}
	})

	t.Run("unexpected status", func(t *testing.T) {
		f, _ := fetcherWith(statusHandler(http.StatusTeapot, nil))
		if _, err := f.Head("https://raw.githubusercontent.com/file"); err == nil || !strings.Contains(err.Error(), "unexpected status 418") {
			t.Errorf("error = %v", err)
		}
	})
}

func TestFetcher_AuthHeaders(t *testing.T) {
	tests := []struct {
		name      string
		url       string
		token     string
		envToken  string
		wantToken string
	}{
		{"explicit token on github", "https://raw.githubusercontent.com/file", "explicit", "env", "Bearer explicit"},
		{"environment is never read", "https://api.github.com/file", "", "env", ""},
		{"no token anywhere", "https://github.com/file", "", "", ""},
		{"other hosts never get the token", "https://example.com/file", "explicit", "env", ""},
		{"plain http never gets the token", "http://raw.githubusercontent.com/file", "explicit", "env", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("GITHUB_TOKEN", tt.envToken)
			client := rmtesting.NewFakeHTTPClient()
			client.OnGet("/file", []byte("x"))

			if _, err := NewFetcherWithClient(client, tt.token).FetchDocs(tt.url); err != nil {
				t.Fatal(err)
			}

			if got := client.Requests()[0].Header.Get("Authorization"); got != tt.wantToken {
				t.Errorf("Authorization = %q, want %q", got, tt.wantToken)
			}
		})
	}
}

func TestFetcher_FetchSchemaFormats(t *testing.T) {
	serve := func(body string) *Fetcher {
		client := rmtesting.NewFakeHTTPClient()
		client.OnGet("/schema.yaml", []byte(body))
		client.OnGet("/schema.json", []byte(body))
		return NewFetcherWithClient(client, "")
	}

	t.Run("yaml is converted to json", func(t *testing.T) {
		got, err := serve("name: aws\nversion: 1.0.0\n").FetchSchema("https://example.com/schema.yaml")
		if err != nil || !strings.Contains(string(got), `"name":"aws"`) {
			t.Errorf("got %s, %v", got, err)
		}
	})

	t.Run("invalid yaml", func(t *testing.T) {
		if _, err := serve("a: [").FetchSchema("https://example.com/schema.yaml"); err == nil || !strings.Contains(err.Error(), "invalid YAML schema") {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("yaml that has no JSON form", func(t *testing.T) {
		if _, err := serve("1.5: a\n").FetchSchema("https://example.com/schema.yaml"); err == nil || !strings.Contains(err.Error(), "failed to convert YAML to JSON") {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("invalid json", func(t *testing.T) {
		if _, err := serve("{nope").FetchSchema("https://example.com/schema.json"); err == nil || !strings.Contains(err.Error(), "invalid JSON schema") {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("fetch failure", func(t *testing.T) {
		if _, err := NewFetcherWithClient(rmtesting.NewFakeHTTPClient(), "").FetchSchema("https://example.com/missing.json"); err == nil {
			t.Error("expected an error")
		}
	})
}

func TestExtractBaseProvider(t *testing.T) {
	f := NewFetcherWithClient(rmtesting.NewFakeHTTPClient(), "")

	got, err := f.ExtractBaseProvider([]byte(`{"parameterization":{"baseProvider":{"name":"terraform","version":"1.2.3"}}}`))
	if err != nil || got == nil || got.Name != "terraform" || got.Version != "1.2.3" {
		t.Errorf("got %+v, %v", got, err)
	}

	if got, err := f.ExtractBaseProvider([]byte(`{"name":"plain"}`)); got != nil || err != nil {
		t.Errorf("no parameterization: got %+v, %v", got, err)
	}

	if got, err := f.ExtractBaseProvider([]byte(`{"parameterization":{}}`)); got != nil || err != nil {
		t.Errorf("no base provider: got %+v, %v", got, err)
	}

	if _, err := f.ExtractBaseProvider([]byte(`{nope`)); err == nil {
		t.Error("expected a JSON error")
	}
}

func TestBuildURLs(t *testing.T) {
	t.Run("schema", func(t *testing.T) {
		tests := []struct {
			name string
			pkg  RegistryPackageYAML
			want string
		}{
			{"explicit URL wins", RegistryPackageYAML{SchemaFileURL: "https://example.com/s.json", RepoURL: "https://github.com/pulumi/pulumi-aws"}, "https://example.com/s.json"},
			{"repo and path, leading slash trimmed, v added", RegistryPackageYAML{RepoURL: "https://github.com/pulumi/pulumi-aws", SchemaFilePath: "/provider/schema.json", Version: "6.0.0"}, "https://raw.githubusercontent.com/pulumi/pulumi-aws/v6.0.0/provider/schema.json"},
			{"repo and path, v kept", RegistryPackageYAML{RepoURL: "https://github.com/pulumi/pulumi-aws", SchemaFilePath: "schema.json", Version: "v6.0.0"}, "https://raw.githubusercontent.com/pulumi/pulumi-aws/v6.0.0/schema.json"},
			{"conventional location", RegistryPackageYAML{RepoURL: "https://github.com/pulumi/pulumi-aws", Name: "aws", Version: "6.0.0"}, "https://raw.githubusercontent.com/pulumi/pulumi-aws/v6.0.0/provider/cmd/pulumi-resource-aws/schema.json"},
			{"conventional location, v kept", RegistryPackageYAML{RepoURL: "https://github.com/pulumi/pulumi-aws", Name: "aws", Version: "v6.0.0"}, "https://raw.githubusercontent.com/pulumi/pulumi-aws/v6.0.0/provider/cmd/pulumi-resource-aws/schema.json"},
			{"nothing to build from", RegistryPackageYAML{Name: "aws"}, ""},
		}
		for _, tt := range tests {
			if got := BuildSchemaURL(&tt.pkg); got != tt.want {
				t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
			}
		}
	})

	t.Run("docs", func(t *testing.T) {
		tests := []struct {
			name   string
			pkg    RegistryPackageYAML
			source string
			want   string
		}{
			{"github", RegistryPackageYAML{RepoURL: "https://github.com/pulumi/pulumi-aws", Version: "6.0.0"}, "pulumi", "https://raw.githubusercontent.com/pulumi/pulumi-aws/v6.0.0/docs/_index.md"},
			{"github, v kept", RegistryPackageYAML{RepoURL: "https://github.com/pulumi/pulumi-aws", Version: "v6.0.0"}, "pulumi", "https://raw.githubusercontent.com/pulumi/pulumi-aws/v6.0.0/docs/_index.md"},
			{"no repo", RegistryPackageYAML{Version: "6.0.0"}, "pulumi", ""},
			{"opentofu", RegistryPackageYAML{Name: "hashicorp-random", Version: "v4.0.0"}, "opentofu", "https://djoiyj6oj2oxz.cloudfront.net/docs/registry.opentofu.org/hashicorp/random/4.0.0/index.md"},
			{"opentofu name without a namespace", RegistryPackageYAML{Name: "random", Version: "4.0.0"}, "opentofu", ""},
		}
		for _, tt := range tests {
			if got := BuildDocsURL(&tt.pkg, tt.source); got != tt.want {
				t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
			}
		}
	})

	t.Run("install configuration", func(t *testing.T) {
		if got := BuildInstallConfigURL(&RegistryPackageYAML{RepoURL: "https://github.com/pulumi/pulumi-aws", Version: "6.0.0"}); got != "https://raw.githubusercontent.com/pulumi/pulumi-aws/v6.0.0/docs/installation-configuration.md" {
			t.Errorf("got %q", got)
		}
		if got := BuildInstallConfigURL(&RegistryPackageYAML{RepoURL: "https://github.com/pulumi/pulumi-aws", Version: "v6.0.0"}); !strings.Contains(got, "/v6.0.0/") || strings.Contains(got, "vv") {
			t.Errorf("got %q", got)
		}
		if got := BuildInstallConfigURL(&RegistryPackageYAML{}); got != "" {
			t.Errorf("got %q, want empty", got)
		}
	})
}
