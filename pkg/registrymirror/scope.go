package registrymirror

import (
	"strings"
	"sync"

	"github.com/Masterminds/semver/v3"
)

type ScopeConfig struct {
	RegistryRepo     string
	Arch             *GitArchaeologist
	PublisherMapping PublisherMapping
}

type ScopeOptions struct {
	Packages     []string // package names, or empty for all
	VersionRange string   // semver constraint (optional)
	MinorCount   int      // 0 = all versions, N = latest N minors per major
	MajorCount   int      // 0 = all majors (only applies when MinorCount > 0)
}

type ScopeBuilder struct {
	arch       *GitArchaeologist
	config     ScopeConfig
	publishers PublisherMapping
}

func NewScopeBuilder(cfg ScopeConfig) (*ScopeBuilder, error) {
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

	return &ScopeBuilder{
		arch:       arch,
		config:     cfg,
		publishers: cfg.PublisherMapping,
	}, nil
}

func (s *ScopeBuilder) Close() error {
	if s.arch != nil {
		return s.arch.Close()
	}
	return nil
}

// ScopeProgressFunc is called twice per package: before (specs=nil) and after (specs set).
type ScopeProgressFunc func(current, total int, pkgName string, specs []PackageSpec)

func (s *ScopeBuilder) Build(opts ScopeOptions) ([]PackageSpec, error) {
	return s.BuildWithProgress(opts, nil)
}

func (s *ScopeBuilder) BuildWithProgress(opts ScopeOptions, progress ScopeProgressFunc) ([]PackageSpec, error) {
	packages := opts.Packages
	if len(packages) == 0 {
		var err error
		packages, err = s.arch.ListAllPackages()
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
			pkgSpecs, _ := s.buildForPackage(name, opts)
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

func (s *ScopeBuilder) buildForPackage(pkgName string, opts ScopeOptions) ([]PackageSpec, error) {
	pkgYAML, err := s.arch.GetCurrentPackage(pkgName)
	if err != nil {
		return nil, err
	}

	source := "pulumi"
	if strings.Contains(pkgYAML.RepoURL, "opentofu") {
		source = "opentofu"
	}

	publisher := s.publishers.Resolve(pkgYAML.Publisher)

	versionStrings, err := s.arch.ListVersionHistory(pkgName)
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
		specs = append(specs, PackageSpec{
			Source:    source,
			Publisher: publisher,
			Name:      pkgName,
			Version:   versionToString(v),
		})
	}

	return specs, nil
}

func versionToString(v *semver.Version) string {
	return v.String()
}
