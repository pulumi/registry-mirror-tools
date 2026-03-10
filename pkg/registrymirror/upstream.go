package registrymirror

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

var rootSchemaPackages = map[string]bool{
	"awsx":           true,
	"eks":            true,
	"aws-apigateway": true,
}

type UpstreamProber struct {
	fetcher      *Fetcher
	concurrency  int
	mu           sync.Mutex
	backoffUntil time.Time
}

func NewUpstreamProber(fetcher *Fetcher, concurrency int) *UpstreamProber {
	if concurrency < 1 {
		concurrency = 2
	}
	return &UpstreamProber{
		fetcher:     fetcher,
		concurrency: concurrency,
	}
}

func (p *UpstreamProber) ProbeSpecs(specs []PackageSpec, progress func(int, int)) ([]PackageSpec, error) {
	if len(specs) == 0 {
		return nil, nil
	}

	type indexedResult struct {
		index int
		spec  PackageSpec
		err   error
	}

	jobs := make(chan int, len(specs))
	results := make(chan indexedResult, len(specs))

	var wg sync.WaitGroup
	for i := 0; i < p.concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				p.waitForBackoff()
				spec, err := p.probeOne(specs[idx])
				results <- indexedResult{index: idx, spec: spec, err: err}
			}
		}()
	}

	for i := range specs {
		jobs <- i
	}
	close(jobs)

	go func() {
		wg.Wait()
		close(results)
	}()

	output := make([]PackageSpec, len(specs))
	completed := 0
	for r := range results {
		output[r.index] = r.spec
		if r.err != nil {
			output[r.index].SchemaURL = ""
		}
		completed++
		if progress != nil {
			progress(completed, len(specs))
		}
	}

	return output, nil
}

func (p *UpstreamProber) waitForBackoff() {
	p.mu.Lock()
	until := p.backoffUntil
	p.mu.Unlock()

	if time.Now().Before(until) {
		time.Sleep(time.Until(until))
	}
}

func (p *UpstreamProber) setBackoff(until time.Time) {
	p.mu.Lock()
	if until.After(p.backoffUntil) {
		p.backoffUntil = until
	}
	p.mu.Unlock()
}

func (p *UpstreamProber) probeOne(spec PackageSpec) (PackageSpec, error) {
	schemaURL, err := p.findSchemaURL(spec)
	if err != nil {
		return spec, err
	}

	spec.SchemaURL = schemaURL
	spec.DocsURL = p.findDocsURL(spec)

	return spec, nil
}

func (p *UpstreamProber) findSchemaURL(spec PackageSpec) (string, error) {
	org := p.resolveOrg(spec.Publisher)
	repoName := p.resolveRepoName(spec.Name)
	version := spec.Version
	if !strings.HasPrefix(version, "v") {
		version = "v" + version
	}

	baseURL := fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s", org, repoName, version)

	var patterns []string
	if rootSchemaPackages[spec.Name] {
		patterns = []string{
			"schema.json",
			"schema.yaml",
		}
	} else {
		patterns = []string{
			fmt.Sprintf("provider/cmd/pulumi-resource-%s/schema.json", spec.Name),
			fmt.Sprintf("provider/cmd/pulumi-resource-%s/schema.yaml", spec.Name),
			"schema.json",
			"schema.yaml",
		}
	}

	for _, pattern := range patterns {
		url := baseURL + "/" + pattern
		exists, err := p.fetcher.Head(url)
		if err != nil {
			if rle, ok := err.(*RateLimitError); ok {
				p.setBackoff(rle.ResetTime)
				return "", err
			}
			continue
		}
		if exists {
			return url, nil
		}
	}

	return "", fmt.Errorf("schema not found for %s", spec.String())
}

func (p *UpstreamProber) findDocsURL(spec PackageSpec) string {
	org := p.resolveOrg(spec.Publisher)
	repoName := p.resolveRepoName(spec.Name)
	version := spec.Version
	if !strings.HasPrefix(version, "v") {
		version = "v" + version
	}

	url := fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s/docs/_index.md", org, repoName, version)
	exists, err := p.fetcher.Head(url)
	if err != nil {
		if rle, ok := err.(*RateLimitError); ok {
			p.setBackoff(rle.ResetTime)
		}
		return ""
	}
	if exists {
		return url
	}
	return ""
}

func (p *UpstreamProber) resolveOrg(publisher string) string {
	switch publisher {
	case "pulumiverse":
		return "pulumiverse"
	default:
		return publisher
	}
}

func (p *UpstreamProber) resolveRepoName(name string) string {
	return "pulumi-" + name
}
