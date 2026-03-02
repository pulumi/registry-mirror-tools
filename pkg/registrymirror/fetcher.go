package registrymirror

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// HTTPClient is an interface for HTTP operations, allowing test fakes.
type HTTPClient interface {
	Do(req *http.Request) (*http.Response, error)
}

// Fetcher handles HTTP requests for schemas and docs.
type Fetcher struct {
	client      HTTPClient
	githubToken string
}

// NewFetcher creates a new fetcher with optional GitHub token.
func NewFetcher(githubToken string) *Fetcher {
	return &Fetcher{
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
		githubToken: githubToken,
	}
}

// NewFetcherWithClient creates a fetcher with a custom HTTP client.
func NewFetcherWithClient(client HTTPClient, githubToken string) *Fetcher {
	return &Fetcher{
		client:      client,
		githubToken: githubToken,
	}
}

// FetchSchema retrieves a schema from the given URL.
// Supports both JSON and YAML schemas - YAML is converted to JSON.
func (f *Fetcher) FetchSchema(url string) ([]byte, error) {
	body, err := f.fetch(url)
	if err != nil {
		return nil, err
	}

	if strings.HasSuffix(strings.ToLower(url), ".yaml") || strings.HasSuffix(strings.ToLower(url), ".yml") {
		var data interface{}
		if err := yaml.Unmarshal(body, &data); err != nil {
			return nil, fmt.Errorf("invalid YAML schema: %w", err)
		}
		jsonBytes, err := json.Marshal(data)
		if err != nil {
			return nil, fmt.Errorf("failed to convert YAML to JSON: %w", err)
		}
		return jsonBytes, nil
	}

	var js json.RawMessage
	if err := json.Unmarshal(body, &js); err != nil {
		return nil, fmt.Errorf("invalid JSON schema: %w", err)
	}

	return body, nil
}

// FetchDocs retrieves documentation markdown from the given URL.
func (f *Fetcher) FetchDocs(url string) (string, error) {
	body, err := f.fetch(url)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// ExtractBaseProvider extracts parameterization info from a schema.
func (f *Fetcher) ExtractBaseProvider(schemaBytes []byte) (*BaseProvider, error) {
	var schema struct {
		Parameterization *struct {
			BaseProvider *struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"baseProvider"`
		} `json:"parameterization"`
	}

	if err := json.Unmarshal(schemaBytes, &schema); err != nil {
		return nil, err
	}

	if schema.Parameterization == nil || schema.Parameterization.BaseProvider == nil {
		return nil, nil
	}

	return &BaseProvider{
		Name:    schema.Parameterization.BaseProvider.Name,
		Version: schema.Parameterization.BaseProvider.Version,
	}, nil
}

func (f *Fetcher) fetch(url string) ([]byte, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}

	f.addAuthHeaders(req)

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("not found: %s", url)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %d for %s", resp.StatusCode, url)
	}

	return io.ReadAll(resp.Body)
}

func (f *Fetcher) addAuthHeaders(req *http.Request) {
	host := req.URL.Host
	if host == "github.com" || host == "api.github.com" || host == "raw.githubusercontent.com" {
		token := f.githubToken
		if token == "" {
			token = os.Getenv("GITHUB_TOKEN")
		}
		if token != "" {
			req.Header.Add("Authorization", "Bearer "+token)
		}
	}
}

// BuildSchemaURL constructs the schema URL from package metadata.
func BuildSchemaURL(pkg *RegistryPackageYAML) string {
	if pkg.SchemaFileURL != "" {
		return pkg.SchemaFileURL
	}

	if pkg.RepoURL != "" && pkg.SchemaFilePath != "" {
		repoSlug := strings.TrimPrefix(pkg.RepoURL, "https://github.com/")
		version := pkg.Version
		if !strings.HasPrefix(version, "v") {
			version = "v" + version
		}
		return fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s",
			repoSlug, version, pkg.SchemaFilePath)
	}

	return ""
}

// BuildDocsURL constructs the docs URL based on package type and source.
func BuildDocsURL(pkg *RegistryPackageYAML, source string) string {
	if source == "opentofu" {
		parts := strings.Split(pkg.Name, "-")
		if len(parts) >= 2 {
			return fmt.Sprintf("https://djoiyj6oj2oxz.cloudfront.net/docs/registry.opentofu.org/%s/%s/%s/index.md",
				parts[0], strings.Join(parts[1:], "-"), normalizeVersion(pkg.Version))
		}
		return ""
	}

	if pkg.RepoURL == "" {
		return ""
	}

	repoSlug := strings.TrimPrefix(pkg.RepoURL, "https://github.com/")
	version := pkg.Version
	if !strings.HasPrefix(version, "v") {
		version = "v" + version
	}
	return fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/docs/_index.md", repoSlug, version)
}

// BuildInstallConfigURL constructs the installation-configuration.md URL.
func BuildInstallConfigURL(pkg *RegistryPackageYAML) string {
	if pkg.RepoURL == "" {
		return ""
	}

	repoSlug := strings.TrimPrefix(pkg.RepoURL, "https://github.com/")
	version := pkg.Version
	if !strings.HasPrefix(version, "v") {
		version = "v" + version
	}
	return fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/docs/installation-configuration.md", repoSlug, version)
}
