package registrymirror

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

type Publisher struct {
	arch                   *GitArchaeologist
	fetcher                *Fetcher
	api                    *APIClient
	config                 PublishConfig
	publishers             PublisherMapping
	mu                     sync.Mutex
	inFlight               map[string]bool
	publishedThisSession   map[string]bool
	publishedVersionsCache PublishedVersionsCache
}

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
	Concurrency        int

	PublisherMapping       PublisherMapping
	PublishedVersionsCache PublishedVersionsCache

	Arch    *GitArchaeologist
	Fetcher *Fetcher
	API     *APIClient
}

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

	api := cfg.API
	if api == nil {
		api = NewAPIClient(cfg.APIURL, cfg.Token)
	}

	arch := cfg.Arch
	if arch == nil {
		arch = NewGitArchaeologist(cfg.RegistryRepo)
	}

	fetcher := cfg.Fetcher
	if fetcher == nil {
		fetcher = NewFetcher(cfg.GithubToken)
	}

	cache := cfg.PublishedVersionsCache
	if cache == nil {
		cache = NewAPIPublishedVersionsCache(api)
	}

	return &Publisher{
		arch:                   arch,
		fetcher:                fetcher,
		api:                    api,
		config:                 cfg,
		publishers:             cfg.PublisherMapping,
		inFlight:               make(map[string]bool),
		publishedThisSession:   make(map[string]bool),
		publishedVersionsCache: cache,
	}
}

// ProgressFunc is called twice per package: before (result=nil) and after (result set).
type ProgressFunc func(current, total int, spec PackageSpec, result *PublishResult)

func (p *Publisher) Publish(specs []PackageSpec) ([]PublishResult, error) {
	return p.PublishWithProgress(specs, nil)
}

func (p *Publisher) PublishWithProgress(specs []PackageSpec, progress ProgressFunc) ([]PublishResult, error) {
	concurrency := p.config.Concurrency
	if concurrency < 1 {
		concurrency = 1
	}

	total := len(specs)
	workOrder := interleaveByPackage(specs)
	work := make(chan int)
	started := make(chan startedNotification, concurrency)
	results := make(chan indexedResult)

	var wg sync.WaitGroup
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range work {
				started <- startedNotification{idx}
				var logBuf strings.Builder
				api := p.api.WithLogWriter(&logBuf)
				result := p.publishOneWithAPI(specs[idx], 0, api)
				results <- indexedResult{idx, result, logBuf.String()}
			}
		}()
	}

	go func() {
		for _, idx := range workOrder {
			work <- idx
		}
		close(work)
		wg.Wait()
		close(started)
		close(results)
	}()

	collected := make([]PublishResult, total)
	startedCount := 0
	completed := 0

	for started != nil || results != nil {
		select {
		case s, ok := <-started:
			if !ok {
				started = nil
				continue
			}
			startedCount++
			if progress != nil {
				progress(startedCount, total, specs[s.idx], nil)
			}
		case ir, ok := <-results:
			if !ok {
				results = nil
				continue
			}
			collected[ir.idx] = ir.result
			completed++
			fmt.Fprintf(os.Stderr, "Finished %s\n", specs[ir.idx].String())
			if ir.logs != "" {
				fmt.Fprint(os.Stderr, ir.logs)
			}
			if progress != nil {
				progress(completed, total, specs[ir.idx], &ir.result)
			}
		}
	}
	return collected, nil
}

type indexedResult struct {
	idx    int
	result PublishResult
	logs   string
}

type startedNotification struct {
	idx int
}

func interleaveByPackage(specs []PackageSpec) []int {
	if len(specs) == 0 {
		return nil
	}

	pkgToIndices := make(map[string][]int)
	var pkgOrder []string

	for i, spec := range specs {
		key := spec.Source + "/" + spec.Publisher + "/" + spec.Name
		if _, seen := pkgToIndices[key]; !seen {
			pkgOrder = append(pkgOrder, key)
		}
		pkgToIndices[key] = append(pkgToIndices[key], i)
	}

	result := make([]int, 0, len(specs))
	round := 0
	for len(result) < len(specs) {
		for _, pkg := range pkgOrder {
			indices := pkgToIndices[pkg]
			if round < len(indices) {
				result = append(result, indices[round])
			}
		}
		round++
	}

	return result
}

func (p *Publisher) publishOneWithAPI(spec PackageSpec, depth int, api *APIClient) PublishResult {
	key := spec.String()

	p.mu.Lock()
	if p.publishedThisSession[key] || p.inFlight[key] {
		p.mu.Unlock()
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
	p.inFlight[key] = true
	p.mu.Unlock()

	defer func() {
		p.mu.Lock()
		delete(p.inFlight, key)
		p.mu.Unlock()
	}()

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
		p.mu.Lock()
		p.publishedThisSession[key] = true
		p.mu.Unlock()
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
		exists, _ := api.CheckVersionExists(depSpec.Source, depSpec.Publisher, depSpec.Name, depSpec.Version)

		p.mu.Lock()
		depPublishedThisSession := p.publishedThisSession[depKey]
		p.mu.Unlock()

		if !exists && !depPublishedThisSession {
			depResult := p.publishOneWithAPI(depSpec, depth+1, api)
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
		p.mu.Lock()
		p.publishedThisSession[key] = true
		p.mu.Unlock()
		return result
	}

	err = p.uploadWithRetry(api, spec, schemaBytes, []byte(docsContent), installConfig, publishedAt)

	if errors.Is(err, ErrAlreadyPublished) {
		result.Status = "skipped"
		result.Reason = "already_published"
		result.ConsoleURL = p.buildConsoleURL(spec)
		result.RegistryURL = spec.RegistryURL()
		p.mu.Lock()
		p.publishedThisSession[key] = true
		p.mu.Unlock()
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
	p.mu.Lock()
	p.publishedThisSession[key] = true
	p.mu.Unlock()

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

func (p *Publisher) uploadWithRetry(api *APIClient, spec PackageSpec, schema, docs, installConfig []byte, publishedAt *int64) error {
	var lastErr error

	for attempt := 0; attempt < p.config.MaxRetries; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * time.Second)
		}

		err := p.upload(api, spec, schema, docs, installConfig, publishedAt)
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

func (p *Publisher) upload(api *APIClient, spec PackageSpec, schema, docs, installConfig []byte, publishedAt *int64) error {
	startResp, err := api.StartPublish(spec.Source, spec.Publisher, spec.Name, spec.Version, publishedAt)
	if err != nil {
		return err
	}

	if err := api.UploadArtifactNamed(startResp.UploadURLs.Schema, schema, "schema"); err != nil {
		return fmt.Errorf("schema upload: %w", err)
	}

	if err := api.UploadArtifactNamed(startResp.UploadURLs.Index, docs, "docs"); err != nil {
		return fmt.Errorf("docs upload: %w", err)
	}

	if installConfig != nil && startResp.UploadURLs.InstallationConfiguration != "" {
		if err := api.UploadArtifactNamed(startResp.UploadURLs.InstallationConfiguration, installConfig, "install-config"); err != nil {
			return fmt.Errorf("install config upload: %w", err)
		}
	}

	if err := api.CompletePublish(spec.Source, spec.Publisher, spec.Name, spec.Version, startResp.OperationID); err != nil {
		return err
	}

	return nil
}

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
