package registrymirror

import (
	"strings"

	"github.com/Masterminds/semver/v3"
)

// ScopeConfig configures the scope builder.
type ScopeConfig struct {
	RegistryRepo string
	Arch         *GitArchaeologist
}

// ScopeOptions configures how to build the package scope.
type ScopeOptions struct {
	Packages       []string // package names, or empty for all
	VersionRange   string   // semver constraint (optional)
	LatestPerMajor bool
	MajorCount     int // 0 = all majors
}

// ScopeBuilder builds lists of package specs from the registry repo.
type ScopeBuilder struct {
	arch   *GitArchaeologist
	config ScopeConfig
}

// NewScopeBuilder creates a new scope builder.
func NewScopeBuilder(cfg ScopeConfig) (*ScopeBuilder, error) {
	arch := cfg.Arch
	if arch == nil {
		var err error
		arch, err = NewGitArchaeologistWithError(cfg.RegistryRepo)
		if err != nil {
			return nil, err
		}
	}
	return &ScopeBuilder{
		arch:   arch,
		config: cfg,
	}, nil
}

// Close releases resources held by the scope builder.
func (s *ScopeBuilder) Close() error {
	if s.arch != nil {
		return s.arch.Close()
	}
	return nil
}

// ScopeProgressFunc is called for each package during enumeration.
// Called twice per package: before (specs=nil) and after (specs set).
type ScopeProgressFunc func(current, total int, pkgName string, specs []PackageSpec)

// Build enumerates package versions from the registry repo history.
func (s *ScopeBuilder) Build(opts ScopeOptions) ([]PackageSpec, error) {
	return s.BuildWithProgress(opts, nil)
}

// BuildWithProgress enumerates versions and calls progress for each package.
func (s *ScopeBuilder) BuildWithProgress(opts ScopeOptions, progress ScopeProgressFunc) ([]PackageSpec, error) {
	packages := opts.Packages
	if len(packages) == 0 {
		var err error
		packages, err = s.arch.ListAllPackages()
		if err != nil {
			return nil, err
		}
	}

	var specs []PackageSpec
	total := len(packages)

	for i, pkgName := range packages {
		if progress != nil {
			progress(i+1, total, pkgName, nil)
		}
		pkgSpecs, err := s.buildForPackage(pkgName, opts)
		if err != nil {
			continue
		}
		specs = append(specs, pkgSpecs...)
		if progress != nil {
			progress(i+1, total, pkgName, pkgSpecs)
		}
	}

	return specs, nil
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

	publisher := ResolvePublisher(pkgYAML.Publisher)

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

	if opts.LatestPerMajor {
		versions = LatestPerMajor(versions, opts.MajorCount)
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

// ResolvePublisher converts a display name to API name.
func ResolvePublisher(displayName string) string {
	if api, ok := PublisherMapping[displayName]; ok {
		return api
	}
	return strings.ToLower(displayName)
}
