package registrymirror

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Digger performs git archaeology and artifact fetching.
type Digger struct {
	arch       *GitArchaeologist
	fetcher    *Fetcher
	publishers PublisherMapping
	outputDir  string
	skipExist  bool
	manifest   *Manifest
}

// DigConfig configures the dig operation.
type DigConfig struct {
	RegistryRepo     string
	OutputDir        string
	GithubToken      string
	SkipExisting     bool
	PublisherMapping PublisherMapping

	Arch    *GitArchaeologist
	Fetcher *Fetcher
}

// NewDigger creates a new digger.
func NewDigger(cfg DigConfig) *Digger {
	if cfg.PublisherMapping == nil {
		panic("PublisherMapping is required")
	}

	arch := cfg.Arch
	if arch == nil {
		arch = NewGitArchaeologist(cfg.RegistryRepo)
	}

	fetcher := cfg.Fetcher
	if fetcher == nil {
		fetcher = NewFetcher(cfg.GithubToken)
	}

	return &Digger{
		arch:       arch,
		fetcher:    fetcher,
		publishers: cfg.PublisherMapping,
		outputDir:  cfg.OutputDir,
		skipExist:  cfg.SkipExisting,
		manifest: &Manifest{
			FetchedAt: time.Now().UTC(),
			Packages:  []ManifestEntry{},
		},
	}
}

// DigResult contains the result of digging a single package.
type DigResult struct {
	Spec    PackageSpec
	Meta    *HugoPackageYAML
	Success bool
	Error   string
	Tried   []string
}

// DigProgressFunc is called for each package during dig.
type DigProgressFunc func(current, total int, spec PackageSpec, result *DigResult)

// Dig processes a list of package specs and writes artifacts to the output directory.
func (d *Digger) Dig(specs []PackageSpec) error {
	return d.DigWithProgress(specs, nil)
}

// DigWithProgress processes specs and calls progress for each.
func (d *Digger) DigWithProgress(specs []PackageSpec, progress DigProgressFunc) error {
	if err := os.MkdirAll(d.outputDir, 0755); err != nil {
		return fmt.Errorf("failed to create output directory: %w", err)
	}

	total := len(specs)
	for i, spec := range specs {
		if progress != nil {
			progress(i+1, total, spec, nil)
		}
		result := d.digOne(spec)
		d.addToManifest(result)
		if progress != nil {
			progress(i+1, total, spec, &result)
		}
	}

	return d.writeManifest()
}

func (d *Digger) digOne(spec PackageSpec) DigResult {
	result := DigResult{Spec: spec}
	pkgDir := filepath.Join(d.outputDir, spec.Name, spec.Version)

	if d.skipExist {
		if _, err := os.Stat(filepath.Join(pkgDir, spec.Name+".yaml")); err == nil {
			result.Success = true
			return result
		}
	}

	commit, err := d.arch.FindVersionCommit(spec.Name, spec.Version)
	if err != nil {
		result.Error = err.Error()
		return result
	}

	pkgYAML, err := d.arch.GetPackageAtCommit(commit, spec.Name)
	if err != nil {
		result.Error = err.Error()
		return result
	}

	foundPublisher := d.publishers.Resolve(pkgYAML.Publisher)
	if foundPublisher != spec.Publisher {
		result.Error = fmt.Sprintf("publisher mismatch: expected %q, found %q in registry", spec.Publisher, foundPublisher)
		return result
	}

	if err := os.MkdirAll(pkgDir, 0755); err != nil {
		result.Error = fmt.Sprintf("failed to create package directory: %v", err)
		return result
	}

	schemaURL := BuildSchemaURL(pkgYAML)
	result.Tried = append(result.Tried, schemaURL)

	schemaBytes, err := d.fetcher.FetchSchema(schemaURL)
	if err != nil {
		result.Error = fmt.Sprintf("schema fetch failed: %v", err)
		return result
	}

	if err := os.WriteFile(filepath.Join(pkgDir, "schema.json"), schemaBytes, 0644); err != nil {
		result.Error = fmt.Sprintf("failed to write schema: %v", err)
		return result
	}

	schemaInfo := d.extractSchemaInfo(schemaBytes)

	docsContent, docsURL, err := d.fetchDocs(spec, pkgYAML, commit)
	if err != nil {
		result.Error = fmt.Sprintf("docs fetch failed: %v", err)
		result.Tried = append(result.Tried, docsURL)
		return result
	}

	docsWithFrontmatter := addFrontmatter(docsContent, docsURL)
	if err := os.WriteFile(filepath.Join(pkgDir, "_index.md"), []byte(docsWithFrontmatter), 0644); err != nil {
		result.Error = fmt.Sprintf("failed to write docs: %v", err)
		return result
	}

	installConfigURL := BuildInstallConfigURL(pkgYAML)
	if installConfigURL != "" {
		if content, err := d.fetcher.FetchDocs(installConfigURL); err == nil {
			contentWithFrontmatter := addFrontmatter(content, installConfigURL)
			os.WriteFile(filepath.Join(pkgDir, "installation-configuration.md"), []byte(contentWithFrontmatter), 0644)
		}
	}

	hugoYAML := &HugoPackageYAML{
		Name:          spec.Name,
		Version:       normalizeVersion(spec.Version),
		Title:         coalesce(schemaInfo.DisplayName, pkgYAML.Title, spec.Name),
		Description:   coalesce(schemaInfo.Description, pkgYAML.Description),
		Publisher:     pkgYAML.Publisher,
		RepoURL:       coalesce(schemaInfo.Repository, pkgYAML.RepoURL),
		SchemaFileURL: schemaURL,
		LogoURL:       coalesce(schemaInfo.LogoURL, pkgYAML.LogoURL),
		Category:      coalesce(pkgYAML.Category, "Cloud"),
		Component:     schemaInfo.IsComponent || pkgYAML.Component,
		Native:        schemaInfo.IsNative || pkgYAML.Native,
		Featured:      FeaturedPackages[spec.Name],
		PackageStatus: PackageStatusFromVersion(spec.Version),
		UpdatedOn:     time.Now().Unix(),
	}

	if pkgYAML.UpdatedOn > 0 {
		hugoYAML.UpdatedOn = pkgYAML.UpdatedOn
	}

	yamlBytes, _ := yaml.Marshal(hugoYAML)
	header := "# WARNING: this file was generated by registry-mirror-dig\n# Do not edit by hand unless you're certain you know what you are doing!\n"
	if err := os.WriteFile(filepath.Join(pkgDir, spec.Name+".yaml"), append([]byte(header), yamlBytes...), 0644); err != nil {
		result.Error = fmt.Sprintf("failed to write YAML: %v", err)
		return result
	}

	result.Meta = hugoYAML
	result.Success = true
	return result
}

type schemaInfo struct {
	DisplayName string
	Description string
	LogoURL     string
	Repository  string
	IsComponent bool
	IsNative    bool
	Keywords    []string
}

func (d *Digger) extractSchemaInfo(schemaBytes []byte) schemaInfo {
	var schema struct {
		DisplayName string   `json:"displayName"`
		Description string   `json:"description"`
		LogoURL     string   `json:"logoUrl"`
		Repository  string   `json:"repository"`
		Attribution string   `json:"attribution"`
		Keywords    []string `json:"keywords"`
	}

	if err := json.Unmarshal(schemaBytes, &schema); err != nil {
		return schemaInfo{}
	}

	info := schemaInfo{
		DisplayName: schema.DisplayName,
		Description: schema.Description,
		LogoURL:     schema.LogoURL,
		Repository:  schema.Repository,
		Keywords:    schema.Keywords,
	}

	for _, kw := range schema.Keywords {
		if kw == "kind/component" {
			info.IsComponent = true
		}
		if kw == "kind/native" {
			info.IsNative = true
		}
	}

	if !info.IsComponent && schema.Attribution == "" {
		info.IsNative = true
	}

	return info
}

func (d *Digger) fetchDocs(spec PackageSpec, pkgYAML *RegistryPackageYAML, commit string) (string, string, error) {
	docsURL := BuildDocsURL(pkgYAML, spec.Source)

	if docsURL != "" {
		content, err := d.fetcher.FetchDocs(docsURL)
		if err == nil {
			return content, docsURL, nil
		}
	}

	content, err := d.arch.GetDocsAtCommit(commit, spec.Name)
	if err == nil {
		return content, "registry:" + commit, nil
	}

	return "", docsURL, fmt.Errorf("docs not found at %s or in registry repo", docsURL)
}

func (d *Digger) addToManifest(result DigResult) {
	entry := ManifestEntry{
		Source:    result.Spec.Source,
		Publisher: result.Spec.Publisher,
		Name:      result.Spec.Name,
		Version:   result.Spec.Version,
	}

	if result.Success && result.Meta != nil {
		entry.Status = "ok"
		entry.Path = filepath.Join(result.Spec.Name, result.Spec.Version)
	} else {
		entry.Status = "failed"
		entry.Error = result.Error
		entry.Tried = result.Tried
	}

	d.manifest.Packages = append(d.manifest.Packages, entry)
}

func (d *Digger) writeManifest() error {
	manifestBytes, err := json.MarshalIndent(d.manifest, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(d.outputDir, "manifest.json"), manifestBytes, 0644)
}

func addFrontmatter(content, sourceURL string) string {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.TrimLeft(content, "\n\t\r ")

	if strings.HasPrefix(content, "---\n") {
		rest := strings.TrimPrefix(content, "---\n")
		header := fmt.Sprintf("---\n# WARNING: this file was fetched from %s\n# Do not edit by hand unless you're certain you know what you are doing!\n", sourceURL)
		return header + rest
	}

	return content
}

func coalesce(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
