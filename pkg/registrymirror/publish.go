package registrymirror

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Publisher handles publishing packages to the registry API.
type Publisher struct {
	arch                   *GitArchaeologist
	fetcher                *Fetcher
	api                    *APIClient
	config                 PublishConfig
	publishers             PublisherMapping
	publishedThisSession   map[string]bool
	publishedVersionsCache PublishedVersionsCache
}

// PublishConfig configures the publisher.
type PublishConfig struct {
	RegistryRepo       string
	APIURL             string
	Token              string
	GithubToken        string
	NoResolveDeps      bool
	MaxDependencyDepth int
	MaxRetries         int
	DryRun             bool
	KeepArtifacts      bool
	TempDir            string

	PublisherMapping       PublisherMapping
	PublishedVersionsCache PublishedVersionsCache
}

// NewPublisher creates a new publisher.
func NewPublisher(cfg PublishConfig) *Publisher {
	if cfg.PublisherMapping == nil {
		panic("PublisherMapping is required")
	}
	if cfg.MaxDependencyDepth == 0 {
		cfg.MaxDependencyDepth = 5
	}
	if cfg.MaxRetries == 0 {
		cfg.MaxRetries = 3
	}

	api := NewAPIClient(cfg.APIURL, cfg.Token)

	cache := cfg.PublishedVersionsCache
	if cache == nil {
		cache = NewAPIPublishedVersionsCache(api)
	}

	return &Publisher{
		arch:                   NewGitArchaeologist(cfg.RegistryRepo),
		fetcher:                NewFetcher(cfg.GithubToken),
		api:                    api,
		config:                 cfg,
		publishers:             cfg.PublisherMapping,
		publishedThisSession:   make(map[string]bool),
		publishedVersionsCache: cache,
	}
}

// ProgressFunc is called for each package before and after processing.
type ProgressFunc func(current, total int, spec PackageSpec, result *PublishResult)

// Publish processes a list of package specs and publishes them.
func (p *Publisher) Publish(specs []PackageSpec) ([]PublishResult, error) {
	return p.PublishWithProgress(specs, nil)
}

// PublishWithProgress processes specs and calls progress for each.
// Progress is called twice per spec: once before (result=nil) and once after (result set).
func (p *Publisher) PublishWithProgress(specs []PackageSpec, progress ProgressFunc) ([]PublishResult, error) {
	var results []PublishResult
	total := len(specs)

	for i, spec := range specs {
		if progress != nil {
			progress(i+1, total, spec, nil)
		}
		result := p.publishOne(spec, 0)
		results = append(results, result)
		if progress != nil {
			progress(i+1, total, spec, &result)
		}
	}

	return results, nil
}

func (p *Publisher) publishOne(spec PackageSpec, depth int) PublishResult {
	key := spec.String()

	if p.publishedThisSession[key] {
		return PublishResult{
			Source:      spec.Source,
			Publisher:   spec.Publisher,
			Package:     spec.Name,
			Version:     spec.Version,
			Status:      "skipped",
			Reason:      "already_published_this_session",
			ConsoleURL:  p.buildConsoleURL(spec),
			RegistryURL: spec.RegistryURL(),
		}
	}

	if depth > p.config.MaxDependencyDepth {
		return PublishResult{
			Source:    spec.Source,
			Publisher: spec.Publisher,
			Package:   spec.Name,
			Version:   spec.Version,
			Status:    "failed",
			Reason:    "max_dependency_depth_exceeded",
		}
	}

	alreadyPublished, err := p.publishedVersionsCache.IsPublished(spec)
	if err == nil && alreadyPublished {
		p.publishedThisSession[key] = true
		return PublishResult{
			Source:      spec.Source,
			Publisher:   spec.Publisher,
			Package:     spec.Name,
			Version:     spec.Version,
			Status:      "skipped",
			Reason:      "already_published",
			ConsoleURL:  p.buildConsoleURL(spec),
			RegistryURL: spec.RegistryURL(),
		}
	}

	result := PublishResult{
		Source:    spec.Source,
		Publisher: spec.Publisher,
		Package:   spec.Name,
		Version:   spec.Version,
	}

	commit, err := p.arch.FindVersionCommit(spec.Name, spec.Version)
	if err != nil {
		result.Status = "failed"
		result.Reason = "version_not_in_registry: " + err.Error()
		return result
	}

	result.RegistryYAML = fmt.Sprintf("https://github.com/pulumi/registry/blob/%s/themes/default/data/registry/packages/%s.yaml", commit, spec.Name)

	pkgYAML, err := p.arch.GetPackageAtCommit(commit, spec.Name)
	if err != nil {
		result.Status = "failed"
		result.Reason = "yaml_parse_failed: " + err.Error()
		return result
	}

	foundPublisher := p.publishers.Resolve(pkgYAML.Publisher)
	if foundPublisher != spec.Publisher {
		result.Status = "failed"
		result.Reason = fmt.Sprintf("publisher_mismatch: expected %q, found %q", spec.Publisher, foundPublisher)
		return result
	}

	schemaURL := BuildSchemaURL(pkgYAML)
	if schemaURL == "" {
		result.Status = "failed"
		var missing []string
		if pkgYAML.SchemaFileURL == "" {
			missing = append(missing, "schema_file_url")
		}
		if pkgYAML.RepoURL == "" {
			missing = append(missing, "repo_url")
		}
		if pkgYAML.SchemaFilePath == "" {
			missing = append(missing, "schema_file_path")
		}
		result.Reason = fmt.Sprintf("no_schema_url: YAML missing %s", strings.Join(missing, ", "))
		return result
	}
	result.Tried = append(result.Tried, schemaURL)

	schemaBytes, err := p.fetcher.FetchSchema(schemaURL)
	if err != nil {
		result.Status = "failed"
		result.Reason = "schema_fetch_failed: " + err.Error()
		return result
	}

	baseProv, _ := p.fetcher.ExtractBaseProvider(schemaBytes)
	if baseProv != nil && !p.config.NoResolveDeps {
		depSpec := PackageSpec{
			Source:    spec.Source,
			Publisher: spec.Publisher,
			Name:      baseProv.Name,
			Version:   baseProv.Version,
		}
		depKey := depSpec.String()
		exists, _ := p.api.CheckVersionExists(depSpec.Source, depSpec.Publisher, depSpec.Name, depSpec.Version)

		if !exists && !p.publishedThisSession[depKey] {
			depResult := p.publishOne(depSpec, depth+1)
			if depResult.Status == "failed" {
				result.Status = "failed"
				result.Reason = fmt.Sprintf("dependency_failed: %s: %s", depKey, depResult.Reason)
				return result
			}
			result.ResolvedDeps = append(result.ResolvedDeps, depKey)
		}
	}

	docsContent, docsURL, err := p.fetchDocs(spec, pkgYAML, commit)
	if err != nil {
		result.Status = "failed"
		result.Reason = "docs_fetch_failed: " + err.Error()
		result.Tried = append(result.Tried, docsURL)
		return result
	}

	var installConfig []byte
	installConfigURL := BuildInstallConfigURL(pkgYAML)
	if installConfigURL != "" {
		if content, err := p.fetcher.FetchDocs(installConfigURL); err == nil {
			installConfig = []byte(content)
		}
	}

	var publishedAt *int64
	if pkgYAML.UpdatedOn > 0 {
		publishedAt = &pkgYAML.UpdatedOn
	}

	if p.config.DryRun {
		result.Status = "dry_run"
		result.ConsoleURL = p.buildConsoleURL(spec)
		result.RegistryURL = spec.RegistryURL()
		p.publishedThisSession[key] = true
		return result
	}

	err = p.uploadWithRetry(spec, schemaBytes, []byte(docsContent), installConfig, publishedAt)

	if errors.Is(err, ErrAlreadyPublished) {
		result.Status = "skipped"
		result.Reason = "already_published"
		result.ConsoleURL = p.buildConsoleURL(spec)
		result.RegistryURL = spec.RegistryURL()
		p.publishedThisSession[key] = true
		return result
	}

	if err != nil {
		result.Status = "failed"
		result.Reason = "publish_failed: " + err.Error()
		return result
	}

	result.Status = "published"
	result.ConsoleURL = p.buildConsoleURL(spec)
	result.RegistryURL = spec.RegistryURL()
	p.publishedThisSession[key] = true

	return result
}

func (p *Publisher) buildConsoleURL(spec PackageSpec) string {
	apiURL := p.config.APIURL
	if apiURL == "" {
		apiURL = "https://api.pulumi.com"
	}

	parsed, err := url.Parse(apiURL)
	if err != nil {
		return ""
	}

	host := parsed.Host
	if strings.HasPrefix(host, "api.") {
		host = "app." + strings.TrimPrefix(host, "api.")
	} else if strings.HasPrefix(host, "api-") {
		host = "app-" + strings.TrimPrefix(host, "api-")
	}

	org := "$ORG"
	if envOrg := os.Getenv("CONSOLE_ORG"); envOrg != "" {
		org = envOrg
	}

	return fmt.Sprintf("%s://%s/%s/idp/registry/%s/%s/%s?version=%s",
		parsed.Scheme, host, org, spec.Source, spec.Publisher, spec.Name, spec.Version)
}

func (p *Publisher) fetchDocs(spec PackageSpec, pkgYAML *RegistryPackageYAML, commit string) (string, string, error) {
	docsURL := BuildDocsURL(pkgYAML, spec.Source)

	if docsURL != "" {
		content, err := p.fetcher.FetchDocs(docsURL)
		if err == nil {
			return content, docsURL, nil
		}
	}

	content, err := p.arch.GetDocsAtCommit(commit, spec.Name)
	if err == nil {
		return content, "registry:" + commit, nil
	}

	return "", docsURL, fmt.Errorf("docs not found at %s or in registry repo", docsURL)
}

func (p *Publisher) uploadWithRetry(spec PackageSpec, schema, docs, installConfig []byte, publishedAt *int64) error {
	var lastErr error

	for attempt := 0; attempt < p.config.MaxRetries; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * time.Second)
		}

		err := p.upload(spec, schema, docs, installConfig, publishedAt)
		if err == nil {
			return nil
		}

		if errors.Is(err, ErrAlreadyPublished) {
			return err
		}

		lastErr = err
	}

	return lastErr
}

func (p *Publisher) upload(spec PackageSpec, schema, docs, installConfig []byte, publishedAt *int64) error {
	startResp, err := p.api.StartPublish(spec.Source, spec.Publisher, spec.Name, spec.Version, publishedAt)
	if err != nil {
		return err
	}

	if err := p.api.UploadArtifactNamed(startResp.UploadURLs.Schema, schema, "schema"); err != nil {
		return fmt.Errorf("schema upload: %w", err)
	}

	if err := p.api.UploadArtifactNamed(startResp.UploadURLs.Index, docs, "docs"); err != nil {
		return fmt.Errorf("docs upload: %w", err)
	}

	if installConfig != nil && startResp.UploadURLs.InstallationConfiguration != "" {
		if err := p.api.UploadArtifactNamed(startResp.UploadURLs.InstallationConfiguration, installConfig, "install-config"); err != nil {
			return fmt.Errorf("install config upload: %w", err)
		}
	}

	if err := p.api.CompletePublish(spec.Source, spec.Publisher, spec.Name, spec.Version, startResp.OperationID); err != nil {
		return err
	}

	return nil
}

// SaveArtifacts saves dug artifacts to a directory (for --keep-artifacts).
func (p *Publisher) SaveArtifacts(spec PackageSpec, schema, docs []byte, meta *HugoPackageYAML) error {
	if p.config.TempDir == "" {
		return nil
	}

	pkgDir := filepath.Join(p.config.TempDir, spec.Name, spec.Version)
	if err := os.MkdirAll(pkgDir, 0755); err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(pkgDir, "schema.json"), schema, 0644); err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(pkgDir, "_index.md"), docs, 0644); err != nil {
		return err
	}

	yamlBytes, _ := yaml.Marshal(meta)
	return os.WriteFile(filepath.Join(pkgDir, spec.Name+".yaml"), yamlBytes, 0644)
}
