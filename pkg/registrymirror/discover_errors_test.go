package registrymirror

import (
	"errors"
	"io"
	"strings"
	"testing"
)

type erroringReader struct{}

func (erroringReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }

func discovererFor(repo GitRepo) *Discoverer {
	d, err := NewDiscoverer(DiscoverConfig{Arch: NewGitArchaeologistWithRepo(repo), PublisherMapping: testPublishers})
	if err != nil {
		panic(err)
	}
	return d
}

func TestNewDiscoverer_RequiresPublisherMapping(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("expected a panic without a publisher mapping")
		}
	}()
	_, _ = NewDiscoverer(DiscoverConfig{})
}

func TestNewDiscoverer_OpensRepositoryFromPath(t *testing.T) {
	if _, err := NewDiscoverer(DiscoverConfig{RegistryRepo: t.TempDir(), PublisherMapping: testPublishers}); err == nil {
		t.Error("expected an error for a path that is not a repository")
	}

	d, err := NewDiscoverer(DiscoverConfig{RegistryRepo: newGitFixture(t), PublisherMapping: testPublishers})
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if err := d.Close(); err != nil {
		t.Errorf("Close() error = %v", err)
	}
}

func TestDiscoverer_CloseWithoutArchaeologist(t *testing.T) {
	if err := (&Discoverer{}).Close(); err != nil {
		t.Errorf("Close() error = %v", err)
	}
}

func TestDiscoverer_ResolveSpecs(t *testing.T) {
	d := discovererFor(setupDiscoverTestRepo())

	resolved, err := d.ResolveSpecs([]PackageSpec{
		{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "6.0.0"},
		{Source: "pulumi", Publisher: "pulumi", Name: "random", Version: "3.0.0"},
	})
	if err != nil || len(resolved) != 2 {
		t.Fatalf("got %v, %v", resolved, err)
	}
	for _, spec := range resolved {
		if spec.SchemaURL == "" || spec.DocsURL == "" || spec.PublishedAt == nil {
			t.Errorf("%s was not fully resolved: %+v", spec.String(), spec)
		}
	}

	if _, err := d.ResolveSpecs([]PackageSpec{{Name: "aws", Version: "0.0.1"}}); err == nil {
		t.Error("expected an error for a version that is not in history")
	}
}

func TestDiscoverer_ResolveSpec_PackageWithoutHistory(t *testing.T) {
	d := discovererFor(failingRepo{commits: []string{"c1"}, files: map[string]string{
		"c1:themes/default/data/registry/packages/aws.yaml": "version: 6.0.0\n",
	}})

	if _, err := d.ResolveSpec(PackageSpec{Name: "aws", Version: "9.9.9"}); err == nil {
		t.Error("expected an error for a version that is not in history")
	}
}

func TestDiscoverer_Discover_ListingError(t *testing.T) {
	d := discovererFor(failingRepo{listErr: errors.New("ls-files failed")})

	if _, err := d.Discover(DiscoverOptions{}); err == nil {
		t.Error("expected the listing error")
	}
}

func TestDiscoverer_Discover_NoPackages(t *testing.T) {
	specs, err := discovererFor(failingRepo{}).Discover(DiscoverOptions{})
	if err != nil || specs != nil {
		t.Errorf("got %v, %v", specs, err)
	}
}

func TestDiscoverer_Discover_SkipsPackagesThatCannotBeDiscovered(t *testing.T) {
	repo := setupDiscoverTestRepo()
	d := discovererFor(repo)

	specs, err := d.Discover(DiscoverOptions{Packages: []string{"missing", "random"}})
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	for _, spec := range specs {
		if spec.Name != "random" {
			t.Errorf("unexpected spec %s for a package that cannot be discovered", spec.String())
		}
	}
	if len(specs) == 0 {
		t.Error("expected random's versions to be discovered")
	}

	specs, err = d.Discover(DiscoverOptions{Packages: []string{"aws"}, VersionRange: "not a range"})
	if err != nil || len(specs) != 0 {
		t.Errorf("invalid range: got %v, %v, want no specs", specs, err)
	}
}

func TestDiscoverer_Discover_PackageWithoutHistory(t *testing.T) {
	d := discovererFor(failingRepo{
		files: map[string]string{"HEAD:themes/default/data/registry/packages/aws.yaml": "version: 6.0.0\n"},
	})

	specs, err := d.Discover(DiscoverOptions{Packages: []string{"aws"}})
	if err != nil || len(specs) != 0 {
		t.Errorf("got %v, %v", specs, err)
	}
}

func TestDiscoverer_Discover_OpenTofuSourceAndMissingCommitURLs(t *testing.T) {
	d := discovererFor(failingRepo{
		commits: []string{"c1", "c2"},
		files: map[string]string{
			"HEAD:themes/default/data/registry/packages/hashicorp-random.yaml": "name: hashicorp-random\nversion: 2.0.0\npublisher: Pulumiverse\nrepo_url: https://github.com/opentofu/x\n",
			"c1:themes/default/data/registry/packages/hashicorp-random.yaml":   "name: hashicorp-random\nversion: 2.0.0\nrepo_url: https://github.com/opentofu/x\n",
			"c2:themes/default/data/registry/packages/hashicorp-random.yaml":   "version: [",
		},
	})

	specs, err := d.Discover(DiscoverOptions{Packages: []string{"hashicorp-random"}})
	if err != nil || len(specs) != 1 {
		t.Fatalf("got %v, %v", specs, err)
	}
	if specs[0].Source != "opentofu" || specs[0].Publisher != "pulumiverse" {
		t.Errorf("source/publisher = %s/%s, want opentofu/pulumiverse", specs[0].Source, specs[0].Publisher)
	}
	if !strings.Contains(specs[0].DocsURL, "registry.opentofu.org/hashicorp/random/2.0.0") {
		t.Errorf("DocsURL = %q", specs[0].DocsURL)
	}
}

func TestDiscoverer_ResolveURLs_MissingHistoryLeavesURLsEmpty(t *testing.T) {
	d := discovererFor(failingRepo{})

	schema, docs, publishedAt := d.resolveURLs("aws", "1.0.0")
	if schema != "" || docs != "" || publishedAt != nil {
		t.Errorf("got %q, %q, %v", schema, docs, publishedAt)
	}

	d = discovererFor(failingRepo{commits: []string{"c1"}, files: map[string]string{
		"c1:themes/default/data/registry/packages/aws.yaml": "version: 1.0.0\n",
	}})
	if schema, _, _ := d.resolveURLs("aws", "1.0.0"); schema != "" {
		t.Errorf("schema = %q, want empty without repo information", schema)
	}
}

func TestParseSpecsFromReader_Errors(t *testing.T) {
	tests := map[string]string{
		"invalid array":  `[{"name":`,
		"invalid ndjson": "{\"name\":\"aws\"}\n{nope\n",
		"invalid line":   "not-a-spec\n",
	}

	for name, input := range tests {
		if _, err := ParseSpecsFromReader(strings.NewReader(input)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}

	if _, err := ParseSpecsFromReader(erroringReader{}); err == nil {
		t.Error("expected the read error")
	}
}

func TestParseSpecsFromReader_Formats(t *testing.T) {
	inputs := map[string]string{
		"array":  `[{"source":"pulumi","publisher":"pulumi","name":"aws","version":"6.0.0"}]`,
		"ndjson": "{\"source\":\"pulumi\",\"publisher\":\"pulumi\",\"name\":\"aws\",\"version\":\"6.0.0\"}\n\n",
		"lines":  "# comment\n\npulumi/pulumi/aws@6.0.0\n",
	}

	for name, input := range inputs {
		specs, err := ParseSpecsFromReader(io.NopCloser(strings.NewReader(input)))
		if err != nil || len(specs) != 1 || specs[0].Name != "aws" || specs[0].Version != "6.0.0" {
			t.Errorf("%s: got %v, %v", name, specs, err)
		}
	}
}

func TestParseSpecsFromReader_NormalizesVersionsInEveryFormat(t *testing.T) {
	for _, input := range []string{
		`{"source":"pulumi","publisher":"pulumi","name":"aws","version":"v6.0.0"}`,
		`[{"source":"pulumi","publisher":"pulumi","name":"aws","version":"v6.0.0"}]`,
	} {
		specs, err := ParseSpecsFromReader(strings.NewReader(input))
		if err != nil || len(specs) != 1 || specs[0].Version != "6.0.0" {
			t.Errorf("%s: got %+v, %v; want version 6.0.0", input, specs, err)
		}
	}
}
