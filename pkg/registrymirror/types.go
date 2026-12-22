package registrymirror

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type PackageSpec struct {
	Source      string `json:"source"`
	Publisher   string `json:"publisher"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	SchemaURL   string `json:"schema_url,omitempty"`
	DocsURL     string `json:"docs_url,omitempty"`
	PublishedAt *int64 `json:"published_at,omitempty"`
}

func ParsePackageSpec(s string) (PackageSpec, error) {
	s = strings.TrimSpace(s)

	if strings.HasPrefix(s, "registry://") {
		s = strings.TrimPrefix(s, "registry://")
		if strings.HasPrefix(s, "packages/") {
			s = strings.TrimPrefix(s, "packages/")
		} else {
			return PackageSpec{}, fmt.Errorf("invalid registry URL: expected packages resource type")
		}
	}

	atIdx := strings.LastIndex(s, "@")
	if atIdx == -1 {
		return PackageSpec{}, fmt.Errorf("invalid format: missing @version")
	}

	path := s[:atIdx]
	version := s[atIdx+1:]

	if version == "" {
		return PackageSpec{}, fmt.Errorf("invalid format: empty version")
	}

	parts := strings.Split(path, "/")
	if len(parts) != 3 {
		return PackageSpec{}, fmt.Errorf("invalid format: expected source/publisher/name@version, got %q", s)
	}

	source, publisher, name := parts[0], parts[1], parts[2]
	if source == "" || publisher == "" || name == "" {
		return PackageSpec{}, fmt.Errorf("invalid format: source, publisher, and name are required")
	}

	return PackageSpec{
		Source:    source,
		Publisher: publisher,
		Name:      name,
		Version:   normalizeVersion(version),
	}, nil
}

func (p PackageSpec) String() string {
	return fmt.Sprintf("%s/%s/%s@%s", p.Source, p.Publisher, p.Name, p.Version)
}

func (p PackageSpec) RegistryURL() string {
	return fmt.Sprintf("registry://packages/%s/%s/%s@%s", p.Source, p.Publisher, p.Name, p.Version)
}

type BaseProvider struct {
	Source    string `json:"source"`
	Publisher string `json:"publisher"`
	Name      string `json:"name"`
	Version   string `json:"version"`
}

type PublishResult struct {
	Source       string   `json:"source"`
	Publisher    string   `json:"publisher"`
	Package      string   `json:"package"`
	Version      string   `json:"version"`
	Status       string   `json:"status"` // "published", "skipped", "failed"
	ConsoleURL   string   `json:"console_url,omitempty"`
	RegistryURL  string   `json:"registry_url,omitempty"`
	RegistryYAML string   `json:"registry_yaml,omitempty"`
	DocsSource   string   `json:"docs_source,omitempty"`
	Reason       string   `json:"reason,omitempty"`
	ResolvedDeps []string `json:"resolved_deps,omitempty"`
	Tried        []string `json:"tried,omitempty"`
}

func (p *RegistryPackageYAML) Source() string {
	if strings.Contains(p.RepoURL, "opentofu") || strings.Contains(p.SchemaFileURL, "registry.opentofu.org") {
		return "opentofu"
	}
	return "pulumi"
}

type RegistryPackageYAML struct {
	Name           string `yaml:"name"`
	Version        string `yaml:"version"`
	Publisher      string `yaml:"publisher"`
	Title          string `yaml:"title"`
	Description    string `yaml:"description"`
	Category       string `yaml:"category"`
	RepoURL        string `yaml:"repo_url"`
	SchemaFileURL  string `yaml:"schema_file_url"`
	SchemaFilePath string `yaml:"schema_file_path"`
	SourceCommit   string `yaml:"source_commit"`
	LogoURL        string `yaml:"logo_url"`
	Native         bool   `yaml:"native"`
	Component      bool   `yaml:"component"`
	Featured       bool   `yaml:"featured"`
	UpdatedOn      int64  `yaml:"updated_on"`
}

type PublisherMapping map[string]string

func (m PublisherMapping) Resolve(displayName string) string {
	if m != nil {
		if api, ok := m[displayName]; ok {
			return api
		}
	}
	return displayName
}

func LoadPublisherMapping(registryRepo string) (PublisherMapping, error) {
	path := filepath.Join(registryRepo, "tools", "resourcedocsgen", "pkg", "publishers", "publisher-names.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read publisher mapping: %w", err)
	}

	var mapping PublisherMapping
	if err := json.Unmarshal(data, &mapping); err != nil {
		return nil, fmt.Errorf("failed to parse publisher mapping: %w", err)
	}

	return mapping, nil
}
