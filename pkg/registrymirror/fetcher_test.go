package registrymirror

import (
	"net/http"
	"testing"

	rmtesting "github.com/pulumi/registry-mirror-tools/pkg/registrymirror/testing"
)

func TestBuildSchemaURL(t *testing.T) {
	tests := []struct {
		name string
		pkg  *RegistryPackageYAML
		want string
	}{
		{
			name: "uses schema_file_url when present",
			pkg: &RegistryPackageYAML{
				SchemaFileURL: "https://example.com/schema.json",
				RepoURL:       "https://github.com/pulumi/pulumi-aws",
				Version:       "4.0.0",
			},
			want: "https://example.com/schema.json",
		},
		{
			name: "builds from repo_url and schema_file_path",
			pkg: &RegistryPackageYAML{
				RepoURL:        "https://github.com/pulumi/pulumi-aws",
				SchemaFilePath: "provider/cmd/pulumi-resource-aws/schema.json",
				Version:        "4.0.0",
			},
			want: "https://raw.githubusercontent.com/pulumi/pulumi-aws/v4.0.0/provider/cmd/pulumi-resource-aws/schema.json",
		},
		{
			name: "adds v prefix to version",
			pkg: &RegistryPackageYAML{
				RepoURL:        "https://github.com/pulumi/pulumi-random",
				SchemaFilePath: "schema.json",
				Version:        "4.0.0",
			},
			want: "https://raw.githubusercontent.com/pulumi/pulumi-random/v4.0.0/schema.json",
		},
		{
			name: "preserves v prefix",
			pkg: &RegistryPackageYAML{
				RepoURL:        "https://github.com/pulumi/pulumi-random",
				SchemaFilePath: "schema.json",
				Version:        "v4.0.0",
			},
			want: "https://raw.githubusercontent.com/pulumi/pulumi-random/v4.0.0/schema.json",
		},
		{
			name: "returns empty when no schema source",
			pkg: &RegistryPackageYAML{
				Version: "4.0.0",
			},
			want: "",
		},
		{
			name: "returns empty when repo_url but no schema_file_path",
			pkg: &RegistryPackageYAML{
				RepoURL: "https://github.com/pulumi/pulumi-aws",
				Version: "4.0.0",
			},
			want: "",
		},
		{
			name: "strips leading slash from schema_file_path",
			pkg: &RegistryPackageYAML{
				RepoURL:        "https://github.com/pulumi/pulumi-azure",
				SchemaFilePath: "/provider/cmd/pulumi-resource-azure/schema.json",
				Version:        "4.28.0",
			},
			want: "https://raw.githubusercontent.com/pulumi/pulumi-azure/v4.28.0/provider/cmd/pulumi-resource-azure/schema.json",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BuildSchemaURL(tt.pkg)
			if got != tt.want {
				t.Errorf("BuildSchemaURL() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBuildDocsURL(t *testing.T) {
	tests := []struct {
		name   string
		pkg    *RegistryPackageYAML
		source string
		want   string
	}{
		{
			name: "pulumi source",
			pkg: &RegistryPackageYAML{
				Name:    "aws",
				RepoURL: "https://github.com/pulumi/pulumi-aws",
				Version: "4.0.0",
			},
			source: "pulumi",
			want:   "https://raw.githubusercontent.com/pulumi/pulumi-aws/v4.0.0/docs/_index.md",
		},
		{
			name: "opentofu source",
			pkg: &RegistryPackageYAML{
				Name:    "hashicorp-random",
				Version: "4.0.0",
			},
			source: "opentofu",
			want:   "https://djoiyj6oj2oxz.cloudfront.net/docs/registry.opentofu.org/hashicorp/random/4.0.0/index.md",
		},
		{
			name: "opentofu source single part name",
			pkg: &RegistryPackageYAML{
				Name:    "random",
				Version: "4.0.0",
			},
			source: "opentofu",
			want:   "",
		},
		{
			name: "empty repo_url for pulumi",
			pkg: &RegistryPackageYAML{
				Name:    "aws",
				Version: "4.0.0",
			},
			source: "pulumi",
			want:   "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BuildDocsURL(tt.pkg, tt.source)
			if got != tt.want {
				t.Errorf("BuildDocsURL() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBuildInstallConfigURL(t *testing.T) {
	tests := []struct {
		name string
		pkg  *RegistryPackageYAML
		want string
	}{
		{
			name: "builds URL from repo",
			pkg: &RegistryPackageYAML{
				RepoURL: "https://github.com/pulumi/pulumi-aws",
				Version: "4.0.0",
			},
			want: "https://raw.githubusercontent.com/pulumi/pulumi-aws/v4.0.0/docs/installation-configuration.md",
		},
		{
			name: "empty when no repo",
			pkg: &RegistryPackageYAML{
				Version: "4.0.0",
			},
			want: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BuildInstallConfigURL(tt.pkg)
			if got != tt.want {
				t.Errorf("BuildInstallConfigURL() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFetcherFetchSchema(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	httpClient.OnGet("/schema.json", []byte(`{"name": "test", "version": "1.0.0"}`))

	fetcher := NewFetcherWithClient(httpClient, "")

	schema, err := fetcher.FetchSchema("https://example.com/schema.json")
	if err != nil {
		t.Fatalf("FetchSchema() error = %v", err)
	}

	if string(schema) != `{"name": "test", "version": "1.0.0"}` {
		t.Errorf("FetchSchema() = %q", string(schema))
	}
}

func TestFetcherFetchSchemaYAML(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	httpClient.OnGet("/schema.yaml", []byte("name: test\nversion: 1.0.0\n"))

	fetcher := NewFetcherWithClient(httpClient, "")

	schema, err := fetcher.FetchSchema("https://example.com/schema.yaml")
	if err != nil {
		t.Fatalf("FetchSchema() YAML error = %v", err)
	}

	if string(schema) != `{"name":"test","version":"1.0.0"}` {
		t.Errorf("FetchSchema() YAML = %q", string(schema))
	}
}

func TestFetcherFetchSchemaYML(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	httpClient.OnGet("/schema.yml", []byte("name: test\n"))

	fetcher := NewFetcherWithClient(httpClient, "")

	_, err := fetcher.FetchSchema("https://example.com/schema.yml")
	if err != nil {
		t.Fatalf("FetchSchema() YML error = %v", err)
	}
}

func TestFetcherFetchSchemaNotFound(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	httpClient.OnGetStatus("/missing.json", http.StatusNotFound, []byte("not found"))

	fetcher := NewFetcherWithClient(httpClient, "")

	_, err := fetcher.FetchSchema("https://example.com/missing.json")
	if err == nil {
		t.Error("FetchSchema() expected error for 404")
	}
}

func TestFetcherFetchSchemaInvalidJSON(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	httpClient.OnGet("/invalid.json", []byte("not json"))

	fetcher := NewFetcherWithClient(httpClient, "")

	_, err := fetcher.FetchSchema("https://example.com/invalid.json")
	if err == nil {
		t.Error("FetchSchema() expected error for invalid JSON")
	}
}

func TestFetcherFetchDocs(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	httpClient.OnGet("/docs/_index.md", []byte("# Documentation\n\nHello world"))

	fetcher := NewFetcherWithClient(httpClient, "")

	docs, err := fetcher.FetchDocs("https://example.com/docs/_index.md")
	if err != nil {
		t.Fatalf("FetchDocs() error = %v", err)
	}

	if docs != "# Documentation\n\nHello world" {
		t.Errorf("FetchDocs() = %q", docs)
	}
}

func TestFetcherExtractBaseProvider(t *testing.T) {
	fetcher := NewFetcher("")

	tests := []struct {
		name     string
		schema   string
		wantBase *BaseProvider
		wantNil  bool
	}{
		{
			name:   "with parameterization",
			schema: rmtesting.SampleParameterizedSchema("my-provider", "1.0.0", "aws", "6.0.0"),
			wantBase: &BaseProvider{
				Name:    "aws",
				Version: "6.0.0",
			},
		},
		{
			name:    "without parameterization",
			schema:  rmtesting.SampleSchema("aws", "6.0.0"),
			wantNil: true,
		},
		{
			name:    "invalid JSON",
			schema:  "not json",
			wantNil: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base, err := fetcher.ExtractBaseProvider([]byte(tt.schema))
			if tt.wantNil {
				if base != nil && err == nil {
					t.Error("ExtractBaseProvider() expected nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("ExtractBaseProvider() error = %v", err)
			}
			if base.Name != tt.wantBase.Name {
				t.Errorf("base.Name = %q, want %q", base.Name, tt.wantBase.Name)
			}
			if base.Version != tt.wantBase.Version {
				t.Errorf("base.Version = %q, want %q", base.Version, tt.wantBase.Version)
			}
		})
	}
}

func TestFetcherAuthHeaders(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	httpClient.OnFunc("GET", "/test", func(req *http.Request) *http.Response {
		auth := req.Header.Get("Authorization")
		if auth != "Bearer test-token" {
			return &http.Response{
				StatusCode: http.StatusUnauthorized,
				Body:       http.NoBody,
			}
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       http.NoBody,
		}
	})

	fetcher := NewFetcherWithClient(httpClient, "test-token")

	_, err := fetcher.FetchDocs("https://raw.githubusercontent.com/test")
	if err != nil {
		t.Errorf("FetchDocs() with auth error = %v", err)
	}
}

func TestFetcherHead(t *testing.T) {
	tests := []struct {
		name          string
		status        int
		wantExists    bool
		wantErr       bool
		wantRateLimit bool
	}{
		{
			name:       "exists returns true",
			status:     http.StatusOK,
			wantExists: true,
		},
		{
			name:       "not found returns false",
			status:     http.StatusNotFound,
			wantExists: false,
		},
		{
			name:          "rate limited returns error",
			status:        http.StatusTooManyRequests,
			wantExists:    false,
			wantErr:       true,
			wantRateLimit: true,
		},
		{
			name:          "forbidden returns rate limit error",
			status:        http.StatusForbidden,
			wantExists:    false,
			wantErr:       true,
			wantRateLimit: true,
		},
		{
			name:       "server error returns error",
			status:     http.StatusInternalServerError,
			wantExists: false,
			wantErr:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			httpClient := rmtesting.NewFakeHTTPClient()
			httpClient.On("HEAD", "/test", tt.status, nil)

			fetcher := NewFetcherWithClient(httpClient, "")

			exists, err := fetcher.Head("https://example.com/test")

			if exists != tt.wantExists {
				t.Errorf("Head() exists = %v, want %v", exists, tt.wantExists)
			}

			if (err != nil) != tt.wantErr {
				t.Errorf("Head() error = %v, wantErr %v", err, tt.wantErr)
			}

			if tt.wantRateLimit {
				if _, ok := err.(*RateLimitError); !ok {
					t.Errorf("Head() expected RateLimitError, got %T", err)
				}
			}
		})
	}
}
