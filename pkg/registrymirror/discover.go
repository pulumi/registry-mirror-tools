package registrymirror

import (
	"bufio"
	"encoding/json"
	"io"
	"strings"
	"sync"

	"github.com/Masterminds/semver/v3"
)

type DiscoverConfig struct {
	RegistryRepo     string
	Arch             *GitArchaeologist
	PublisherMapping PublisherMapping
}

type DiscoverOptions struct {
	Packages     []string
	VersionRange string
	MinorCount   int
	MajorCount   int
}

type Discoverer struct {
	arch       *GitArchaeologist
	config     DiscoverConfig
	publishers PublisherMapping
}

func NewDiscoverer(cfg DiscoverConfig) (*Discoverer, error) {
	if cfg.PublisherMapping == nil {
		panic("PublisherMapping is required")
	}

	arch := cfg.Arch
	if arch == nil {
		var err error
		arch, err = NewGitArchaeologistWithError(cfg.RegistryRepo)
		if err != nil {
			return nil, err
		}
	}

	return &Discoverer{
		arch:       arch,
		config:     cfg,
		publishers: cfg.PublisherMapping,
	}, nil
}

func (d *Discoverer) Close() error {
	if d.arch != nil {
		return d.arch.Close()
	}
	return nil
}

type DiscoverProgressFunc func(current, total int, pkgName string, specs []PackageSpec)

func (d *Discoverer) Discover(opts DiscoverOptions) ([]PackageSpec, error) {
	return d.DiscoverWithProgress(opts, nil)
}

func (d *Discoverer) DiscoverWithProgress(opts DiscoverOptions, progress DiscoverProgressFunc) ([]PackageSpec, error) {
	packages := opts.Packages
	if len(packages) == 0 {
		var err error
		packages, err = d.arch.ListAllPackages()
		if err != nil {
			return nil, err
		}
	}

	total := len(packages)
	if total == 0 {
		return nil, nil
	}

	type result struct {
		index   int
		pkgName string
		specs   []PackageSpec
	}

	results := make(chan result, total)
	var wg sync.WaitGroup

	for i, pkgName := range packages {
		wg.Add(1)
		go func(idx int, name string) {
			defer wg.Done()
			pkgSpecs, _ := d.discoverForPackage(name, opts)
			results <- result{index: idx, pkgName: name, specs: pkgSpecs}
		}(i, pkgName)
	}

	go func() {
		wg.Wait()
		close(results)
	}()

	var allSpecs []PackageSpec
	completed := 0
	for r := range results {
		completed++
		if progress != nil {
			progress(completed, total, r.pkgName, r.specs)
		}
		allSpecs = append(allSpecs, r.specs...)
	}

	return allSpecs, nil
}

func (d *Discoverer) discoverForPackage(pkgName string, opts DiscoverOptions) ([]PackageSpec, error) {
	pkgYAML, err := d.arch.GetCurrentPackage(pkgName)
	if err != nil {
		return nil, err
	}

	source := "pulumi"
	if strings.Contains(pkgYAML.RepoURL, "opentofu") {
		source = "opentofu"
	}

	publisher := d.publishers.Resolve(pkgYAML.Publisher)

	versionStrings, err := d.arch.ListVersionHistory(pkgName)
	if err != nil {
		return nil, err
	}

	versions := ParseVersions(versionStrings)
	if len(versions) == 0 {
		return nil, nil
	}

	if opts.VersionRange != "" {
		versions, err = FilterByRange(versions, opts.VersionRange)
		if err != nil {
			return nil, err
		}
	}

	if opts.MinorCount > 0 || opts.MajorCount > 0 {
		versions = FilterVersions(versions, opts.MajorCount, opts.MinorCount)
	} else {
		SortVersions(versions)
	}

	var specs []PackageSpec
	for _, v := range versions {
		version := versionToString(v)
		spec := PackageSpec{
			Source:    source,
			Publisher: publisher,
			Name:      pkgName,
			Version:   version,
		}

		schemaURL, docsURL, publishedAt := d.resolveURLs(pkgName, version)
		spec.SchemaURL = schemaURL
		spec.DocsURL = docsURL
		spec.PublishedAt = publishedAt

		specs = append(specs, spec)
	}

	return specs, nil
}

func (d *Discoverer) resolveURLs(pkgName, version string) (schemaURL, docsURL string, publishedAt *int64) {
	commit, err := d.arch.FindVersionCommit(pkgName, version)
	if err != nil {
		return "", "", nil
	}

	pkgYAML, err := d.arch.GetPackageAtCommit(commit, pkgName)
	if err != nil {
		return "", "", nil
	}

	source := "pulumi"
	if strings.Contains(pkgYAML.RepoURL, "opentofu") {
		source = "opentofu"
	}

	return BuildSchemaURL(pkgYAML), BuildDocsURL(pkgYAML, source), &pkgYAML.UpdatedOn
}

func (d *Discoverer) ResolveSpec(spec PackageSpec) (PackageSpec, error) {
	commit, err := d.arch.FindVersionCommit(spec.Name, spec.Version)
	if err != nil {
		return spec, err
	}

	pkgYAML, err := d.arch.GetPackageAtCommit(commit, spec.Name)
	if err != nil {
		return spec, err
	}

	spec.SchemaURL = BuildSchemaURL(pkgYAML)
	spec.DocsURL = BuildDocsURL(pkgYAML, spec.Source)
	spec.PublishedAt = &pkgYAML.UpdatedOn
	return spec, nil
}

func (d *Discoverer) ResolveSpecs(specs []PackageSpec) ([]PackageSpec, error) {
	resolved := make([]PackageSpec, len(specs))
	for i, spec := range specs {
		r, err := d.ResolveSpec(spec)
		if err != nil {
			return nil, err
		}
		resolved[i] = r
	}
	return resolved, nil
}

func ParseSpecsFromReader(r io.Reader) ([]PackageSpec, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}

	input := strings.TrimSpace(string(data))
	if input == "" {
		return nil, nil
	}

	if strings.HasPrefix(input, "[") {
		var specs []PackageSpec
		if err := json.Unmarshal([]byte(input), &specs); err != nil {
			return nil, err
		}
		return specs, nil
	}

	if strings.HasPrefix(input, "{") {
		return parseNDJSON(input)
	}

	return parseLineSpecs(input)
}

func parseNDJSON(input string) ([]PackageSpec, error) {
	var specs []PackageSpec
	scanner := bufio.NewScanner(strings.NewReader(input))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var spec PackageSpec
		if err := json.Unmarshal([]byte(line), &spec); err != nil {
			return nil, err
		}
		specs = append(specs, spec)
	}
	return specs, scanner.Err()
}

func parseLineSpecs(input string) ([]PackageSpec, error) {
	var specs []PackageSpec
	scanner := bufio.NewScanner(strings.NewReader(input))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		spec, err := ParsePackageSpec(line)
		if err != nil {
			return nil, err
		}
		specs = append(specs, spec)
	}
	return specs, scanner.Err()
}

func versionToString(v *semver.Version) string {
	return v.String()
}
