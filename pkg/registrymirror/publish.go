package registrymirror

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

type Publisher struct {
	fetcher                *Fetcher
	api                    *APIClient
	arch                   *GitArchaeologist
	config                 PublishConfig
	mu                     sync.Mutex
	inFlight               map[string]bool
	publishedThisSession   map[string]bool
	dependencyLocks        map[string]*sync.Mutex
	dependencyLockOwners   map[string]int
	workersWaitingFor      map[int]string
	nextWorker             int
	publishedVersionsCache PublishedVersionsCache
}

type PublishConfig struct {
	APIURL             string
	Token              string
	GithubToken        string
	RegistryRepoPath   string
	NoResolveDeps      bool
	MaxDependencyDepth int
	MaxRetries         int
	DryRun             bool
	Concurrency        int
	ConsoleOrg         string
	PublisherMapping   PublisherMapping
	Log                io.Writer

	PublishedVersionsCache PublishedVersionsCache

	Fetcher *Fetcher
	API     *APIClient
}

func NewPublisher(cfg PublishConfig) *Publisher {
	if cfg.MaxDependencyDepth == 0 {
		cfg.MaxDependencyDepth = 5
	}
	if cfg.MaxRetries == 0 {
		cfg.MaxRetries = 3
	}

	if cfg.Log == nil {
		cfg.Log = io.Discard
	}

	api := cfg.API
	if api == nil {
		api = NewAPIClient(cfg.APIURL, cfg.Token)
	}

	fetcher := cfg.Fetcher
	if fetcher == nil {
		fetcher = NewFetcher(cfg.GithubToken)
	}

	cache := cfg.PublishedVersionsCache
	if cache == nil {
		cache = NewAPIPublishedVersionsCache(api)
	}

	var arch *GitArchaeologist
	if cfg.RegistryRepoPath != "" {
		arch, _ = NewGitArchaeologistWithError(cfg.RegistryRepoPath)
	}

	return &Publisher{
		fetcher:                fetcher,
		api:                    api,
		arch:                   arch,
		config:                 cfg,
		inFlight:               make(map[string]bool),
		publishedThisSession:   make(map[string]bool),
		dependencyLocks:        make(map[string]*sync.Mutex),
		dependencyLockOwners:   make(map[string]int),
		workersWaitingFor:      make(map[int]string),
		publishedVersionsCache: cache,
	}
}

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
			_, _ = fmt.Fprintf(p.config.Log, "Finished %s\n", specs[ir.idx].String())
			if ir.logs != "" {
				_, _ = fmt.Fprint(p.config.Log, ir.logs)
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
	p.mu.Lock()
	p.nextWorker++
	worker := p.nextWorker
	p.mu.Unlock()

	// A dependent publishing this version as its base provider takes the same lock, so it waits for this publish to finish.
	unlock, _ := p.lockDependency(spec.String(), worker)
	defer unlock()
	return p.publishWithAncestors(spec, depth, api, nil, worker)
}

func (p *Publisher) publishWithAncestors(spec PackageSpec, depth int, api *APIClient, ancestors []string, worker int) PublishResult {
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

	if spec.SchemaURL == "" {
		result.Status = "skipped"
		result.Reason = "no_schema_url"
		return result
	}

	schemaBytes, schemaURL, err := p.fetchSchemaWithFallback(spec.SchemaURL)
	result.Tried = append(result.Tried, schemaURL)
	if err != nil {
		result.Status = "failed"
		result.Reason = "schema_fetch_failed: " + err.Error()
		return result
	}

	schemaBytes, err = rewriteSchemaVersion(schemaBytes, spec.Version)
	if err != nil {
		result.Status = "failed"
		result.Reason = "schema_version_rewrite_failed: " + err.Error()
		return result
	}

	baseProv, _ := p.fetcher.ExtractBaseProvider(schemaBytes)
	if baseProv != nil {
		baseSpec, err := p.identifyBaseProvider(baseProv)
		if err != nil {
			result.Status = "failed"
			result.Reason = fmt.Sprintf("dependency_unresolvable: %s@%s: %v", baseProv.Name, baseProv.Version, err)
			return result
		}
		if failure := p.ensureBaseProvider(baseSpec, depth, api, append(ancestors, key), worker, &result); failure != "" {
			result.Status = "failed"
			result.Reason = failure
			return result
		}
	}

	docsContent, docsTried, err := p.fetchDocs(spec)
	result.Tried = append(result.Tried, docsTried...)
	if err != nil {
		result.Status = "failed"
		result.Reason = "docs_fetch_failed: " + err.Error()
		return result
	}
	result.DocsSource = docsTried[len(docsTried)-1]

	if p.config.DryRun {
		result.Status = "dry_run"
		result.ConsoleURL = p.buildConsoleURL(spec)
		result.RegistryURL = spec.RegistryURL()
		p.mu.Lock()
		p.publishedThisSession[key] = true
		p.mu.Unlock()
		return result
	}

	err = p.uploadWithRetry(api, UploadParams{
		Spec:   spec,
		Schema: schemaBytes,
		Docs:   []byte(docsContent),
	})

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

func (p *Publisher) ensureBaseProvider(base PackageSpec, depth int, api *APIClient, ancestors []string, worker int, result *PublishResult) string {
	key := base.String()

	if slices.Contains(ancestors, key) {
		return "dependency_cycle: " + strings.Join(append(slices.Clone(ancestors), key), " -> ")
	}

	unlock, cycle := p.lockDependency(key, worker)
	if cycle {
		return "dependency_cycle: " + strings.Join(append(slices.Clone(ancestors), key), " -> ") + " (through another worker)"
	}
	defer unlock()

	exists, err := api.CheckVersionExists(base.Source, base.Publisher, base.Name, base.Version)
	if err != nil && !p.config.DryRun {
		return fmt.Sprintf("dependency_check_failed: %s: %v", key, err)
	}

	p.mu.Lock()
	publishedThisSession := p.publishedThisSession[key]
	p.mu.Unlock()

	if exists || publishedThisSession {
		return ""
	}

	if p.config.NoResolveDeps {
		return "dependency_missing: " + key
	}

	resolved, err := p.resolveDependency(base)
	if err != nil {
		return fmt.Sprintf("dependency_unresolvable: %s: %v", key, err)
	}

	dependency := p.publishWithAncestors(resolved, depth+1, api, ancestors, worker)
	switch {
	case dependency.Status == "published" || dependency.Status == "dry_run":
		result.ResolvedDeps = append(result.ResolvedDeps, key)
		return ""
	case dependency.Status == "skipped" && dependency.Reason == "already_published":
		return ""
	case dependency.Status == "failed":
		return fmt.Sprintf("dependency_failed: %s: %s", key, dependency.Reason)
	default:
		return fmt.Sprintf("dependency_failed: %s: %s %s", key, dependency.Status, dependency.Reason)
	}
}

func (p *Publisher) identifyBaseProvider(base *BaseProvider) (PackageSpec, error) {
	if p.arch == nil {
		return PackageSpec{}, fmt.Errorf("no registry repository to look up its publisher")
	}

	source, publisher, err := p.arch.PackageIdentity(base.Name, p.config.PublisherMapping)
	if err != nil {
		return PackageSpec{}, fmt.Errorf("cannot look up its publisher in the registry repository: %w", err)
	}

	return PackageSpec{Source: source, Publisher: publisher, Name: base.Name, Version: normalizeVersion(base.Version)}, nil
}

func (p *Publisher) resolveDependency(spec PackageSpec) (PackageSpec, error) {
	if p.arch != nil {
		if resolved, err := p.arch.ResolveSpec(spec); err == nil && resolved.SchemaURL != "" {
			return resolved, nil
		}
	}

	return NewUpstreamProber(p.fetcher, 1).probeOne(spec)
}

// lockDependency takes the lock for one package version. It returns cycle instead of blocking when waiting would deadlock: the lock's owner is, through other workers' waits, waiting on a lock this worker holds.
func (p *Publisher) lockDependency(key string, worker int) (unlock func(), cycle bool) {
	p.mu.Lock()
	lock, ok := p.dependencyLocks[key]
	if !ok {
		lock = &sync.Mutex{}
		p.dependencyLocks[key] = lock
	}
	for target := key; ; {
		owner, held := p.dependencyLockOwners[target]
		if !held {
			break
		}
		if owner == worker {
			p.mu.Unlock()
			return nil, true
		}
		next, waiting := p.workersWaitingFor[owner]
		if !waiting {
			break
		}
		target = next
	}
	p.workersWaitingFor[worker] = key
	p.mu.Unlock()

	lock.Lock()

	p.mu.Lock()
	delete(p.workersWaitingFor, worker)
	p.dependencyLockOwners[key] = worker
	p.mu.Unlock()

	return func() {
		p.mu.Lock()
		delete(p.dependencyLockOwners, key)
		p.mu.Unlock()
		lock.Unlock()
	}, false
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
	if p.config.ConsoleOrg != "" {
		org = p.config.ConsoleOrg
	}

	return fmt.Sprintf("%s://%s/%s/idp/registry/%s/%s/%s?version=%s",
		parsed.Scheme, host, org, spec.Source, spec.Publisher, spec.Name, spec.Version)
}

func (p *Publisher) fetchSchemaWithFallback(primaryURL string) ([]byte, string, error) {
	urls := []string{primaryURL}

	if strings.HasSuffix(primaryURL, "/schema.json") {
		base := strings.TrimSuffix(primaryURL, "/schema.json")
		urls = append(urls, base+"/schema.yaml", base+"/schema.yml")
	}

	var lastErr error
	for _, url := range urls {
		data, err := p.fetcher.FetchSchema(url)
		if err == nil {
			return data, url, nil
		}
		lastErr = err
	}

	return nil, strings.Join(urls, ", "), lastErr
}

func (p *Publisher) fetchDocs(spec PackageSpec) (string, []string, error) {
	var tried []string

	if spec.DocsURL != "" {
		tried = append(tried, spec.DocsURL)
		content, err := p.fetcher.FetchDocs(spec.DocsURL)
		if err == nil {
			return content, tried, nil
		}
	}

	if p.arch == nil {
		if len(tried) == 0 {
			return "", nil, fmt.Errorf("missing docs_url in spec and no registry fallback available")
		}
		return "", tried, fmt.Errorf("docs fetch failed")
	}

	commit, findErr := p.arch.FindVersionCommit(spec.Name, spec.Version)
	if findErr != nil {
		return "", tried, fmt.Errorf("registry fallback failed: %v", findErr)
	}

	registryDocs, archErr := p.arch.GetDocsAtCommit(commit, spec.Name)
	if archErr != nil {
		return "", tried, fmt.Errorf("registry fallback failed: %v", archErr)
	}

	fallbackURL := fmt.Sprintf("registry:%s@%s", spec.Name, commit[:7])
	return registryDocs, append(tried, fallbackURL), nil
}

type UploadParams struct {
	Spec          PackageSpec
	Schema        []byte
	Docs          []byte
	InstallConfig []byte
}

func (p *Publisher) uploadWithRetry(api *APIClient, params UploadParams) error {
	var lastErr error

	for attempt := 0; attempt < p.config.MaxRetries; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * time.Second)
		}

		err := p.upload(api, params)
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

func (p *Publisher) upload(api *APIClient, params UploadParams) error {
	spec := params.Spec
	startResp, err := api.StartPublish(spec.Source, spec.Publisher, spec.Name, spec.Version, spec.PublishedAt)
	if err != nil {
		return err
	}

	if err := api.UploadArtifactNamed(startResp.UploadURLs.Schema, params.Schema, "schema"); err != nil {
		return fmt.Errorf("schema upload: %w", err)
	}

	if err := api.UploadArtifactNamed(startResp.UploadURLs.Index, params.Docs, "docs"); err != nil {
		return fmt.Errorf("docs upload: %w", err)
	}

	if params.InstallConfig != nil && startResp.UploadURLs.InstallationConfiguration != "" {
		if err := api.UploadArtifactNamed(startResp.UploadURLs.InstallationConfiguration, params.InstallConfig, "install-config"); err != nil {
			return fmt.Errorf("install config upload: %w", err)
		}
	}

	if err := api.CompletePublish(spec.Source, spec.Publisher, spec.Name, spec.Version, startResp.OperationID); err != nil {
		return err
	}

	return nil
}

func rewriteSchemaVersion(schema []byte, targetVersion string) ([]byte, error) {
	var partial map[string]json.RawMessage
	if err := json.Unmarshal(schema, &partial); err != nil {
		return schema, err
	}

	raw, ok := partial["version"]
	if !ok {
		return schema, nil
	}

	var current string
	if err := json.Unmarshal(raw, &current); err != nil {
		return schema, nil
	}

	if current == targetVersion {
		return schema, nil
	}

	replacement, _ := json.Marshal(targetVersion)
	partial["version"] = json.RawMessage(replacement)
	return json.Marshal(partial)
}
