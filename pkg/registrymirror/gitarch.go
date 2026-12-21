package registrymirror

import (
	"fmt"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type GitArchaeologist struct {
	repo GitRepo
}

func NewGitArchaeologistWithError(repoPath string) (*GitArchaeologist, error) {
	repo, err := OpenGitRepo(repoPath)
	if err != nil {
		return nil, err
	}
	return &GitArchaeologist{repo: repo}, nil
}

func NewGitArchaeologistWithRepo(repo GitRepo) *GitArchaeologist {
	return &GitArchaeologist{repo: repo}
}

func (g *GitArchaeologist) FindVersionCommit(pkgName, version string) (string, error) {
	if g.repo == nil {
		return "", fmt.Errorf("repository not initialized")
	}

	yamlPath := filepath.Join("themes/default/data/registry/packages", pkgName+".yaml")

	commits, err := g.repo.FileCommits(yamlPath)
	if err != nil {
		return "", fmt.Errorf("failed to get commits for %s: %w", pkgName, err)
	}

	normalizedTarget := normalizeVersion(version)
	for _, commit := range commits {
		yamlContent, err := g.repo.ReadFileAt(commit, yamlPath)
		if err != nil {
			continue
		}

		var pkg RegistryPackageYAML
		if err := yaml.Unmarshal(yamlContent, &pkg); err != nil {
			continue
		}

		if normalizeVersion(pkg.Version) == normalizedTarget {
			return commit, nil
		}
	}

	return "", fmt.Errorf("version %s not found in git history for %s", version, pkgName)
}

func (g *GitArchaeologist) GetPackageAtCommit(commit, pkgName string) (*RegistryPackageYAML, error) {
	if g.repo == nil {
		return nil, fmt.Errorf("repository not initialized")
	}

	yamlPath := filepath.Join("themes/default/data/registry/packages", pkgName+".yaml")

	yamlContent, err := g.repo.ReadFileAt(commit, yamlPath)
	if err != nil {
		return nil, fmt.Errorf("failed to get %s at commit %s: %w", pkgName, commit, err)
	}

	var pkg RegistryPackageYAML
	if err := yaml.Unmarshal(yamlContent, &pkg); err != nil {
		return nil, fmt.Errorf("failed to parse YAML for %s at commit %s: %w", pkgName, commit, err)
	}

	return &pkg, nil
}

func (g *GitArchaeologist) GetDocsAtCommit(commit, pkgName string) (string, error) {
	if g.repo == nil {
		return "", fmt.Errorf("repository not initialized")
	}

	docsPath := filepath.Join("themes/default/content/registry/packages", pkgName, "_index.md")
	content, err := g.repo.ReadFileAt(commit, docsPath)
	if err != nil {
		return "", err
	}
	return string(content), nil
}

func (g *GitArchaeologist) GetInstallConfigAtCommit(commit, pkgName string) (string, error) {
	if g.repo == nil {
		return "", fmt.Errorf("repository not initialized")
	}

	docsPath := filepath.Join("themes/default/content/registry/packages", pkgName, "installation-configuration.md")
	content, err := g.repo.ReadFileAt(commit, docsPath)
	if err != nil {
		return "", err
	}
	return string(content), nil
}

func (g *GitArchaeologist) ListAllPackages() ([]string, error) {
	if g.repo == nil {
		return nil, fmt.Errorf("repository not initialized")
	}

	files, err := g.repo.ListFiles("themes/default/data/registry/packages/*.yaml")
	if err != nil {
		return nil, fmt.Errorf("failed to list packages: %w", err)
	}

	var packages []string
	for _, file := range files {
		base := filepath.Base(file)
		name := strings.TrimSuffix(base, ".yaml")
		packages = append(packages, name)
	}

	return packages, nil
}

func (g *GitArchaeologist) GetCurrentPackage(pkgName string) (*RegistryPackageYAML, error) {
	return g.GetPackageAtCommit("HEAD", pkgName)
}

func (g *GitArchaeologist) ListVersionHistory(pkgName string) ([]string, error) {
	if g.repo == nil {
		return nil, fmt.Errorf("repository not initialized")
	}

	yamlPath := filepath.Join("themes/default/data/registry/packages", pkgName+".yaml")

	commits, err := g.repo.FileCommits(yamlPath)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]bool)
	var versions []string

	for _, commit := range commits {
		yamlContent, err := g.repo.ReadFileAt(commit, yamlPath)
		if err != nil {
			continue
		}

		var pkg RegistryPackageYAML
		if err := yaml.Unmarshal(yamlContent, &pkg); err != nil {
			continue
		}

		v := normalizeVersion(pkg.Version)
		if !seen[v] {
			seen[v] = true
			versions = append(versions, v)
		}
	}

	return versions, nil
}

func (g *GitArchaeologist) PackageIdentity(name string, publishers PublisherMapping) (source, publisher string, err error) {
	pkg, err := g.GetCurrentPackage(name)
	if err != nil {
		return "", "", err
	}
	return pkg.Source(), publishers.Resolve(pkg.Publisher), nil
}

func (g *GitArchaeologist) ResolveSpec(spec PackageSpec) (PackageSpec, error) {
	commit, err := g.FindVersionCommit(spec.Name, spec.Version)
	if err != nil {
		return spec, err
	}

	pkgYAML, err := g.GetPackageAtCommit(commit, spec.Name)
	if err != nil {
		return spec, err
	}

	spec.SchemaURL = BuildSchemaURL(pkgYAML)
	spec.DocsURL = BuildDocsURL(pkgYAML, spec.Source)
	spec.PublishedAt = &pkgYAML.UpdatedOn
	return spec, nil
}

func (g *GitArchaeologist) Close() error {
	if g.repo != nil {
		return g.repo.Close()
	}
	return nil
}

func normalizeVersion(v string) string {
	return strings.TrimPrefix(v, "v")
}
