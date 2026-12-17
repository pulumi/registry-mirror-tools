package registrymirror

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	rmtesting "github.com/pulumi/registry-mirror-tools/pkg/registrymirror/testing"
)

type stubCache struct {
	published bool
	err       error
}

func (s stubCache) IsPublished(PackageSpec) (bool, error) { return s.published, s.err }

func publisherWith(client HTTPClient, cfg PublishConfig) *Publisher {
	cfg.API = NewAPIClientWithHTTPClient("https://api.example.com", "token", client)
	cfg.Fetcher = NewFetcherWithClient(client, "")
	return NewPublisher(cfg)
}

func schemaWithBase(name, version, baseName, baseVersion string) string {
	return `{"name":"` + name + `","version":"` + version + `","parameterization":{"baseProvider":{"name":"` + baseName + `","version":"` + baseVersion + `"}}}`
}

func TestPublisher_SkipsVersionsTheCacheReportsAsPublished(t *testing.T) {
	client := setupPublishTestDeps()
	p := publisherWith(client, PublishConfig{PublishedVersionsCache: stubCache{published: true}})

	results, _ := p.Publish([]PackageSpec{testSpec()})

	if results[0].Status != "skipped" || results[0].Reason != "already_published" {
		t.Errorf("got %q / %q", results[0].Status, results[0].Reason)
	}
	for _, req := range client.Requests() {
		if req.URL.Host == "raw.githubusercontent.com" {
			t.Errorf("fetched %s for a version that is already published", req.URL)
		}
	}
}

func TestPublisher_CacheErrorsDoNotBlockPublishing(t *testing.T) {
	client := setupPublishTestDeps()
	p := publisherWith(client, PublishConfig{DryRun: true, PublishedVersionsCache: stubCache{err: errors.New("api down")}})

	results, _ := p.Publish([]PackageSpec{testSpec()})

	if results[0].Status != "dry_run" {
		t.Errorf("Status = %q, want dry_run", results[0].Status)
	}
}

func TestPublisher_DependencyDepthLimit(t *testing.T) {
	client := rmtesting.NewFakeHTTPClient()
	p := publisherWith(client, PublishConfig{})

	result := p.publishOneWithAPI(testSpec(), 6, p.api)
	if result.Status != "failed" || result.Reason != "max_dependency_depth_exceeded" {
		t.Errorf("got %q / %q", result.Status, result.Reason)
	}
}

func TestPublisher_SchemaFallsBackToYAMLNextToJSON(t *testing.T) {
	client := rmtesting.NewFakeHTTPClient()
	client.OnGet("/pulumi/pulumi-testpkg/v1.0.0/provider/cmd/pulumi-resource-testpkg/schema.yaml", []byte("name: testpkg\nversion: 1.0.0\n"))
	p := publisherWith(client, PublishConfig{})

	data, url, err := p.fetchSchemaWithFallback("https://raw.githubusercontent.com/pulumi/pulumi-testpkg/v1.0.0/provider/cmd/pulumi-resource-testpkg/schema.json")
	if err != nil || !strings.HasSuffix(url, "/schema.yaml") || !strings.Contains(string(data), `"name":"testpkg"`) {
		t.Errorf("got %s from %q, %v", data, url, err)
	}

	_, tried, err := p.fetchSchemaWithFallback("https://raw.githubusercontent.com/pulumi/pulumi-other/v1.0.0/schema.json")
	if err == nil || strings.Count(tried, ",") != 2 {
		t.Errorf("tried = %q, err = %v, want all three locations reported", tried, err)
	}

	_, tried, err = p.fetchSchemaWithFallback("https://example.com/schema.yaml")
	if err == nil || strings.Contains(tried, ",") {
		t.Errorf("tried = %q, err = %v, want only the one URL for a non-json schema", tried, err)
	}
}

func TestPublisher_FetchDocs(t *testing.T) {
	registryDocs := "themes/default/content/registry/packages/testpkg/_index.md"
	registryYAML := "themes/default/data/registry/packages/testpkg.yaml"

	repoWith := func(files map[string]string) *GitArchaeologist {
		return NewGitArchaeologistWithRepo(failingRepo{commits: []string{"abcdef0123"}, files: files})
	}

	tests := []struct {
		name      string
		docsURL   string
		arch      *GitArchaeologist
		wantDocs  string
		wantTried int
		wantErr   string
	}{
		{"no URL and no registry", "", nil, "", 0, "missing docs_url in spec and no registry fallback available"},
		{"URL fails and no registry", "https://example.com/missing.md", nil, "", 1, "docs fetch failed"},
		{
			"registry fallback", "https://example.com/missing.md",
			repoWith(map[string]string{"abcdef0123:" + registryYAML: "version: 1.0.0\n", "abcdef0123:" + registryDocs: "from registry"}),
			"from registry", 2, "",
		},
		{"registry has no such version", "", repoWith(map[string]string{"abcdef0123:" + registryYAML: "version: 9.0.0\n"}), "", 0, "registry fallback failed: version 1.0.0 not found"},
		{"registry has no docs", "", repoWith(map[string]string{"abcdef0123:" + registryYAML: "version: 1.0.0\n"}), "", 0, "registry fallback failed"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := publisherWith(rmtesting.NewFakeHTTPClient(), PublishConfig{})
			p.arch = tt.arch
			spec := testSpec()
			spec.DocsURL = tt.docsURL

			docs, tried, err := p.fetchDocs(spec)

			if tt.wantErr == "" {
				if err != nil || docs != tt.wantDocs {
					t.Fatalf("got %q, %v", docs, err)
				}
				if last := tried[len(tried)-1]; last != "registry:testpkg@abcdef0" {
					t.Errorf("last tried = %q", last)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want %q", err, tt.wantErr)
			}
			if len(tried) != tt.wantTried {
				t.Errorf("tried = %v, want %d entries", tried, tt.wantTried)
			}
		})
	}
}

func TestPublisher_FetchDocsPrefersTheSpecURL(t *testing.T) {
	client := rmtesting.NewFakeHTTPClient()
	client.OnGet("/docs.md", []byte("from url"))
	p := publisherWith(client, PublishConfig{})
	p.arch = NewGitArchaeologistWithRepo(failingRepo{})
	spec := testSpec()
	spec.DocsURL = "https://raw.githubusercontent.com/docs.md"

	docs, tried, err := p.fetchDocs(spec)
	if err != nil || docs != "from url" || len(tried) != 1 {
		t.Errorf("got %q, %v, %v", docs, tried, err)
	}
}

func TestPublisher_BuildConsoleURL(t *testing.T) {
	spec := PackageSpec{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "6.0.0"}

	tests := []struct {
		name string
		cfg  PublishConfig
		want string
	}{
		{"default API", PublishConfig{}, "https://app.pulumi.com/$ORG/idp/registry/pulumi/pulumi/aws?version=6.0.0"},
		{"api. host", PublishConfig{APIURL: "https://api.example.com"}, "https://app.example.com/$ORG/idp/registry/pulumi/pulumi/aws?version=6.0.0"},
		{"api- host", PublishConfig{APIURL: "https://api-staging.example.com"}, "https://app-staging.example.com/$ORG/idp/registry/pulumi/pulumi/aws?version=6.0.0"},
		{"other host", PublishConfig{APIURL: "http://localhost:8080"}, "http://localhost:8080/$ORG/idp/registry/pulumi/pulumi/aws?version=6.0.0"},
		{"configured org", PublishConfig{ConsoleOrg: "acme"}, "https://app.pulumi.com/acme/idp/registry/pulumi/pulumi/aws?version=6.0.0"},
		{"unparsable API URL", PublishConfig{APIURL: "://bad"}, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := NewPublisher(tt.cfg)
			if got := p.buildConsoleURL(spec); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPublisher_UploadSteps(t *testing.T) {
	tests := []struct {
		name       string
		failPath   string
		failMethod string
		wantErr    string
		wantPaths  []string
	}{
		{"everything succeeds", "", "", "", []string{"/upload/schema", "/upload/index", "/upload/install", "/complete"}},
		{"schema upload fails", "/upload/schema", "PUT", "schema upload", []string{"/upload/schema"}},
		{"docs upload fails", "/upload/index", "PUT", "docs upload", []string{"/upload/schema", "/upload/index"}},
		{"install config upload fails", "/upload/install", "PUT", "install config upload", []string{"/upload/schema", "/upload/index", "/upload/install"}},
		{"complete fails", "/complete", "POST", "complete publish failed", []string{"/upload/schema", "/upload/index", "/upload/install", "/complete"}},
		{"start fails", "/versions", "POST", "start publish failed", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := rmtesting.NewFakeHTTPClient()
			client.OnFunc("POST", "/api/registry/packages/pulumi/pulumi/testpkg/versions", func(*http.Request) *http.Response {
				if tt.failPath == "/versions" {
					return response(http.StatusInternalServerError, "no", nil)
				}
				return response(http.StatusOK, rmtesting.StartPublishResponseJSON("op"), nil)
			})
			client.OnFunc("PUT", "/upload/*", func(req *http.Request) *http.Response {
				if req.Method == tt.failMethod && strings.HasSuffix(req.URL.Path, tt.failPath) {
					return response(http.StatusForbidden, "denied", nil)
				}
				return response(http.StatusOK, "", nil)
			})
			client.OnFunc("POST", "/api/registry/packages/pulumi/pulumi/testpkg/versions/1.0.0/complete", func(*http.Request) *http.Response {
				if tt.failPath == "/complete" {
					return response(http.StatusInternalServerError, "no", nil)
				}
				return response(http.StatusOK, "", nil)
			})
			p := publisherWith(client, PublishConfig{})

			err := p.upload(p.api, UploadParams{Spec: testSpec(), Schema: []byte("s"), Docs: []byte("d"), InstallConfig: []byte("i")})

			if tt.wantErr == "" && err != nil {
				t.Fatalf("error = %v", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("error = %v, want %q", err, tt.wantErr)
			}

			var got []string
			for _, req := range client.Requests() {
				switch {
				case req.Method == "PUT":
					got = append(got, req.URL.Path)
				case strings.HasSuffix(req.URL.Path, "/complete"):
					got = append(got, "/complete")
				}
			}
			if strings.Join(got, " ") != strings.Join(tt.wantPaths, " ") {
				t.Errorf("steps = %v, want %v", got, tt.wantPaths)
			}
		})
	}
}

func TestPublisher_UploadSkipsInstallConfigWithoutAnUploadURL(t *testing.T) {
	client := rmtesting.NewFakeHTTPClient()
	client.OnPost("/api/registry/packages/pulumi/pulumi/testpkg/versions", http.StatusOK,
		[]byte(`{"operationId":"op","uploadURLs":{"schema":"https://storage.example.com/upload/schema","index":"https://storage.example.com/upload/index"}}`))
	client.OnPut("/upload/*", http.StatusOK, nil)
	client.OnPost("/api/registry/packages/pulumi/pulumi/testpkg/versions/1.0.0/complete", http.StatusOK, nil)
	p := publisherWith(client, PublishConfig{})

	if err := p.upload(p.api, UploadParams{Spec: testSpec(), Schema: []byte("s"), Docs: []byte("d"), InstallConfig: []byte("i")}); err != nil {
		t.Fatalf("error = %v", err)
	}

	for _, req := range client.Requests() {
		if strings.HasSuffix(req.URL.Path, "/install") {
			t.Errorf("uploaded install configuration to %s", req.URL)
		}
	}
}
