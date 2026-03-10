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

type HTTPClient interface {
	Do(req *http.Request) (*http.Response, error)
}

type Fetcher struct {
	client      HTTPClient
	githubToken string
}

func NewFetcher(githubToken string) *Fetcher {
	return &Fetcher{
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
		githubToken: githubToken,
	}
}

func NewFetcherWithClient(client HTTPClient, githubToken string) *Fetcher {
	return &Fetcher{
		client:      client,
		githubToken: githubToken,
	}
}

// FetchSchema converts YAML schemas to JSON since the API only accepts JSON.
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

func (f *Fetcher) FetchDocs(url string) (string, error) {
	body, err := f.fetch(url)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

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

type RateLimitError struct {
	ResetTime time.Time
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("rate limited until %s", e.ResetTime.Format(time.RFC3339))
}

func (f *Fetcher) Head(url string) (exists bool, err error) {
	req, err := http.NewRequest("HEAD", url, nil)
	if err != nil {
		return false, err
	}

	f.addAuthHeaders(req)

	resp, err := f.client.Do(req)
	if err != nil {
		return false, fmt.Errorf("request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	case http.StatusTooManyRequests, http.StatusForbidden:
		resetHeader := resp.Header.Get("X-RateLimit-Reset")
		var resetTime time.Time
		if resetHeader != "" {
			var ts int64
			if _, err := fmt.Sscanf(resetHeader, "%d", &ts); err == nil && ts > 0 {
				resetTime = time.Unix(ts, 0)
			}
		}
		if resetTime.IsZero() {
			resetTime = time.Now().Add(60 * time.Second)
		}
		return false, &RateLimitError{ResetTime: resetTime}
	default:
		return false, fmt.Errorf("unexpected status %d for %s", resp.StatusCode, url)
	}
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
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("not found: %s (if this URL exists, check GITHUB_TOKEN is set and valid)", url)
	}

	if resp.StatusCode == http.StatusTooManyRequests {
		remaining := resp.Header.Get("X-RateLimit-Remaining")
		resetTime := resp.Header.Get("X-RateLimit-Reset")
		return nil, fmt.Errorf("rate limited: remaining=%s reset=%s url=%s", remaining, resetTime, url)
	}

	if resp.StatusCode == http.StatusForbidden {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("forbidden (bad token or no access): %s url=%s", string(body), url)
	}

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("unexpected status %d for %s: %s", resp.StatusCode, url, string(body))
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
		schemaPath := strings.TrimPrefix(pkg.SchemaFilePath, "/")
		return fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s",
			repoSlug, version, schemaPath)
	}

	if pkg.RepoURL != "" && pkg.Name != "" && pkg.Version != "" {
		repoSlug := strings.TrimPrefix(pkg.RepoURL, "https://github.com/")
		version := pkg.Version
		if !strings.HasPrefix(version, "v") {
			version = "v" + version
		}
		return fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/provider/cmd/pulumi-resource-%s/schema.json",
			repoSlug, version, pkg.Name)
	}

	return ""
}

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
