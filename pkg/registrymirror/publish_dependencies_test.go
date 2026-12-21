package registrymirror

import (
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	rmtesting "github.com/pulumi/registry-mirror-tools/pkg/registrymirror/testing"
)

const (
	baseKey          = "pulumi/pulumi/terraform-provider@1.0.1"
	basePath         = "/api/registry/packages/pulumi/pulumi/terraform-provider/versions"
	registryCommit   = "abcdef0123"
	baseYAMLPath     = "themes/default/data/registry/packages/terraform-provider.yaml"
	registryBaseYAML = "name: terraform-provider\npublisher: Pulumi\nversion: v1.0.1\nrepo_url: https://github.com/pulumi/pulumi-terraform-provider\nschema_file_url: https://example.com/base/schema.json\nupdated_on: 1700000000\n"
)

type dependencyFixture struct {
	client        *rmtesting.FakeHTTPClient
	mu            sync.Mutex
	events        []string
	baseStarts    atomic.Int32
	basePublished atomic.Bool
}

func (f *dependencyFixture) record(event string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, event)
}

func (f *dependencyFixture) indexOf(event string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, e := range f.events {
		if e == event {
			return i
		}
	}
	return -1
}

func dependentSpec(name string) PackageSpec {
	return PackageSpec{
		Source: "opentofu", Publisher: "coder", Name: name, Version: "2.19.0",
		SchemaURL: "https://example.com/" + name + "/schema.json",
		DocsURL:   "https://example.com/" + name + "/docs.md",
	}
}

func newDependencyFixture(dependents ...string) *dependencyFixture {
	f := &dependencyFixture{client: rmtesting.NewFakeHTTPClient()}

	for _, name := range dependents {
		f.client.OnGet("/"+name+"/schema.json", []byte(schemaWithBase(name, "2.19.0", "terraform-provider", "1.0.1")))
		f.client.OnGet("/"+name+"/docs.md", []byte("docs of "+name))
		path := "/api/registry/packages/opentofu/coder/" + name + "/versions"
		f.client.OnFunc("POST", path, func(*http.Request) *http.Response {
			f.record("start:" + name)
			return response(http.StatusOK, rmtesting.StartPublishResponseJSON("op-"+name), nil)
		})
		f.client.OnFunc("POST", path+"/2.19.0/complete", func(*http.Request) *http.Response {
			f.record("complete:" + name)
			return response(http.StatusOK, "", nil)
		})
	}

	f.client.OnFunc("GET", basePath+"/1.0.1", func(*http.Request) *http.Response {
		if f.basePublished.Load() {
			return response(http.StatusOK, "", nil)
		}
		return response(http.StatusNotFound, "", nil)
	})
	f.client.OnFunc("POST", basePath, func(*http.Request) *http.Response {
		f.baseStarts.Add(1)
		f.record("start:base")
		return response(http.StatusOK, rmtesting.StartPublishResponseJSON("op-base"), nil)
	})
	f.client.OnFunc("POST", basePath+"/1.0.1/complete", func(*http.Request) *http.Response {
		f.basePublished.Store(true)
		f.record("complete:base")
		return response(http.StatusOK, "", nil)
	})
	f.client.OnPut("/upload/*", http.StatusOK, nil)

	return f
}

func (f *dependencyFixture) serveBaseFromRegistryHistory() *GitArchaeologist {
	f.client.OnGet("/base/schema.json", []byte(rmtesting.SampleSchema("terraform-provider", "1.0.1")))
	f.client.OnGet("/pulumi/pulumi-terraform-provider/v1.0.1/docs/_index.md", []byte("base docs"))
	return registryWithBaseProvider()
}

func registryWithBaseProvider() *GitArchaeologist {
	return NewGitArchaeologistWithRepo(failingRepo{
		commits: []string{registryCommit},
		files: map[string]string{
			registryCommit + ":" + baseYAMLPath: registryBaseYAML,
			"HEAD:" + baseYAMLPath:              registryBaseYAML,
		},
	})
}

func registryKnowingOnlyTheLatestBaseProvider() *GitArchaeologist {
	return NewGitArchaeologistWithRepo(failingRepo{
		files: map[string]string{"HEAD:" + baseYAMLPath: strings.Replace(registryBaseYAML, "v1.0.1", "v1.3.0", 1)},
	})
}

func (f *dependencyFixture) serveBaseFromUpstream() {
	root := "/pulumi/pulumi-terraform-provider/v1.0.1"
	f.client.OnGet(root+"/provider/cmd/pulumi-resource-terraform-provider/schema.json", []byte(rmtesting.SampleSchema("terraform-provider", "1.0.1")))
	f.client.On("HEAD", root+"/provider/cmd/pulumi-resource-terraform-provider/schema.json", http.StatusOK, nil)
	f.client.OnGet(root+"/docs/_index.md", []byte("base docs"))
	f.client.On("HEAD", root+"/docs/_index.md", http.StatusOK, nil)
}

func TestPublisher_PublishesTheBaseProviderBeforeTheDependent(t *testing.T) {
	f := newDependencyFixture("coder")
	p := publisherWith(f.client, PublishConfig{PublisherMapping: testPublishers})
	p.arch = f.serveBaseFromRegistryHistory()

	results, _ := p.Publish([]PackageSpec{dependentSpec("coder")})

	r := results[0]
	if r.Status != "published" || len(r.ResolvedDeps) != 1 || r.ResolvedDeps[0] != baseKey {
		t.Fatalf("got %q (%s) with deps %v", r.Status, r.Reason, r.ResolvedDeps)
	}
	if f.indexOf("complete:base") < 0 || f.indexOf("complete:base") > f.indexOf("start:coder") {
		t.Errorf("events = %v, want the base provider completed before the dependent starts", f.events)
	}
}

func TestPublisher_BaseProviderLivesUnderPulumiNotTheDependentsPublisher(t *testing.T) {
	f := newDependencyFixture("coder")
	p := publisherWith(f.client, PublishConfig{PublisherMapping: testPublishers})
	p.arch = f.serveBaseFromRegistryHistory()

	_, _ = p.Publish([]PackageSpec{dependentSpec("coder")})

	var checked bool
	for _, req := range f.client.Requests() {
		if req.Method == "GET" && req.URL.Path == basePath+"/1.0.1" {
			checked = true
		}
		if strings.Contains(req.URL.Path, "/opentofu/coder/terraform-provider") {
			t.Errorf("looked for the base provider under the dependent's publisher: %s", req.URL.Path)
		}
	}
	if !checked {
		t.Error("never checked whether the base provider is published under pulumi/pulumi")
	}
}

func TestPublisher_ResolvesTheBaseProviderUpstreamWhenTheRegistryLacksIt(t *testing.T) {
	f := newDependencyFixture("coder")
	f.serveBaseFromUpstream()
	p := publisherWith(f.client, PublishConfig{PublisherMapping: testPublishers})
	p.arch = registryKnowingOnlyTheLatestBaseProvider()

	results, _ := p.Publish([]PackageSpec{dependentSpec("coder")})

	if results[0].Status != "published" || len(results[0].ResolvedDeps) != 1 {
		t.Errorf("got %q (%s) with deps %v", results[0].Status, results[0].Reason, results[0].ResolvedDeps)
	}
	if f.baseStarts.Load() != 1 {
		t.Errorf("base provider started %d times, want 1", f.baseStarts.Load())
	}
}

func TestPublisher_FailsWhenTheBaseProviderCannotBeResolved(t *testing.T) {
	f := newDependencyFixture("coder")
	p := publisherWith(f.client, PublishConfig{PublisherMapping: testPublishers})
	p.arch = registryKnowingOnlyTheLatestBaseProvider()

	results, _ := p.Publish([]PackageSpec{dependentSpec("coder")})

	if results[0].Status != "failed" || !strings.HasPrefix(results[0].Reason, "dependency_unresolvable: "+baseKey) {
		t.Errorf("got %q / %q", results[0].Status, results[0].Reason)
	}
	if f.indexOf("start:coder") >= 0 {
		t.Error("published the dependent without its base provider")
	}
}

func TestPublisher_FailsWhenPublishingTheBaseProviderFails(t *testing.T) {
	f := newDependencyFixture("coder")
	p := publisherWith(f.client, PublishConfig{PublisherMapping: testPublishers, MaxRetries: 1})
	p.arch = f.serveBaseFromRegistryHistory()
	f.client.OnPost(basePath, http.StatusInternalServerError, []byte("boom"))

	results, _ := p.Publish([]PackageSpec{dependentSpec("coder")})

	if results[0].Status != "failed" || !strings.HasPrefix(results[0].Reason, "dependency_failed: "+baseKey+": publish_failed") {
		t.Errorf("got %q / %q", results[0].Status, results[0].Reason)
	}
}

func TestPublisher_DoesNotResolveABaseProviderThatIsAlreadyPublished(t *testing.T) {
	f := newDependencyFixture("coder")
	f.basePublished.Store(true)
	p := publisherWith(f.client, PublishConfig{PublisherMapping: testPublishers})
	p.arch = registryKnowingOnlyTheLatestBaseProvider()

	results, _ := p.Publish([]PackageSpec{dependentSpec("coder")})

	if results[0].Status != "published" || len(results[0].ResolvedDeps) != 0 {
		t.Errorf("got %q with deps %v", results[0].Status, results[0].ResolvedDeps)
	}
	if f.baseStarts.Load() != 0 {
		t.Error("published a base provider that already exists")
	}
}

func TestPublisher_NoResolveDepsFailsWhenTheBaseProviderIsMissing(t *testing.T) {
	f := newDependencyFixture("coder")
	p := publisherWith(f.client, PublishConfig{PublisherMapping: testPublishers, NoResolveDeps: true})
	p.arch = f.serveBaseFromRegistryHistory()

	results, _ := p.Publish([]PackageSpec{dependentSpec("coder")})

	if results[0].Status != "failed" || results[0].Reason != "dependency_missing: "+baseKey {
		t.Errorf("got %q / %q", results[0].Status, results[0].Reason)
	}
	if f.baseStarts.Load() != 0 || f.indexOf("start:coder") >= 0 {
		t.Errorf("events = %v, want nothing published", f.events)
	}
}

func TestPublisher_NoResolveDepsPublishesWhenTheBaseProviderExists(t *testing.T) {
	f := newDependencyFixture("coder")
	f.basePublished.Store(true)
	p := publisherWith(f.client, PublishConfig{PublisherMapping: testPublishers, NoResolveDeps: true})
	p.arch = registryKnowingOnlyTheLatestBaseProvider()

	results, _ := p.Publish([]PackageSpec{dependentSpec("coder")})

	if results[0].Status != "published" {
		t.Errorf("got %q / %q", results[0].Status, results[0].Reason)
	}
}

func TestPublisher_BaseProviderCheckFailure(t *testing.T) {
	t.Run("fails a real publish", func(t *testing.T) {
		f := newDependencyFixture("coder")
		f.client.OnGetStatus(basePath+"/1.0.1", http.StatusInternalServerError, nil)
		p := publisherWith(f.client, PublishConfig{PublisherMapping: testPublishers})
		p.arch = registryKnowingOnlyTheLatestBaseProvider()

		results, _ := p.Publish([]PackageSpec{dependentSpec("coder")})

		if results[0].Status != "failed" || !strings.HasPrefix(results[0].Reason, "dependency_check_failed: "+baseKey) {
			t.Errorf("got %q / %q", results[0].Status, results[0].Reason)
		}
	})

	t.Run("does not stop a dry run", func(t *testing.T) {
		f := newDependencyFixture("coder")
		f.client.OnGetStatus(basePath+"/1.0.1", http.StatusUnauthorized, nil)
		p := publisherWith(f.client, PublishConfig{PublisherMapping: testPublishers, DryRun: true})
		p.arch = f.serveBaseFromRegistryHistory()

		results, _ := p.Publish([]PackageSpec{dependentSpec("coder")})

		if results[0].Status != "dry_run" || len(results[0].ResolvedDeps) != 1 {
			t.Errorf("got %q (%s) with deps %v", results[0].Status, results[0].Reason, results[0].ResolvedDeps)
		}
	})
}

func TestPublisher_DependentsSharingABaseProviderPublishItOnce(t *testing.T) {
	f := newDependencyFixture("coder", "datadog", "okta")
	p := publisherWith(f.client, PublishConfig{PublisherMapping: testPublishers, Concurrency: 3})
	p.arch = f.serveBaseFromRegistryHistory()

	results, err := p.Publish([]PackageSpec{dependentSpec("coder"), dependentSpec("datadog"), dependentSpec("okta")})
	if err != nil {
		t.Fatal(err)
	}

	for _, r := range results {
		if r.Status != "published" {
			t.Errorf("%s: got %q (%s)", r.Package, r.Status, r.Reason)
		}
	}
	if f.baseStarts.Load() != 1 {
		t.Errorf("base provider started %d times, want once", f.baseStarts.Load())
	}
	for _, name := range []string{"coder", "datadog", "okta"} {
		if f.indexOf("complete:base") > f.indexOf("start:"+name) {
			t.Errorf("%s started before the base provider completed: %v", name, f.events)
		}
	}
}

func TestPublisher_BaseProviderThatDependsOnItselfFailsInsteadOfWaitingForever(t *testing.T) {
	f := newDependencyFixture("coder")
	f.client.OnGet("/base/schema.json", []byte(schemaWithBase("terraform-provider", "1.0.1", "terraform-provider", "1.0.1")))
	f.client.OnGet("/pulumi/pulumi-terraform-provider/v1.0.1/docs/_index.md", []byte("base docs"))
	p := publisherWith(f.client, PublishConfig{PublisherMapping: testPublishers})
	p.arch = registryWithBaseProvider()

	results, _ := p.Publish([]PackageSpec{dependentSpec("coder")})

	want := "dependency_failed: " + baseKey + ": dependency_cycle: opentofu/coder/coder@2.19.0 -> " + baseKey + " -> " + baseKey
	if results[0].Status != "failed" || results[0].Reason != want {
		t.Errorf("got %q / %q, want %q", results[0].Status, results[0].Reason, want)
	}
}

func TestPublisher_BaseProviderIdentityComesFromTheRegistryRepository(t *testing.T) {
	f := newDependencyFixture("coder")
	f.client.OnGetStatus("/api/registry/packages/pulumi/acme/terraform-provider/versions/1.0.1", http.StatusOK, nil)
	p := publisherWith(f.client, PublishConfig{PublisherMapping: PublisherMapping{"Pulumi": "acme"}})
	p.arch = registryKnowingOnlyTheLatestBaseProvider()

	results, _ := p.Publish([]PackageSpec{dependentSpec("coder")})

	if results[0].Status != "published" || len(results[0].ResolvedDeps) != 0 {
		t.Fatalf("got %q (%s) with deps %v", results[0].Status, results[0].Reason, results[0].ResolvedDeps)
	}
	for _, req := range f.client.Requests() {
		if strings.Contains(req.URL.Path, "pulumi/pulumi/terraform-provider") {
			t.Errorf("assumed the base provider belongs to pulumi/pulumi: %s", req.URL.Path)
		}
	}
}

func TestPublisher_BaseProviderFromAnOpenTofuRepositoryKeepsThatSource(t *testing.T) {
	f := newDependencyFixture("coder")
	f.client.OnGetStatus("/api/registry/packages/opentofu/acme/terraform-provider/versions/1.0.1", http.StatusOK, nil)
	p := publisherWith(f.client, PublishConfig{PublisherMapping: PublisherMapping{"Pulumi": "acme"}})
	p.arch = NewGitArchaeologistWithRepo(failingRepo{files: map[string]string{
		"HEAD:" + baseYAMLPath: "name: terraform-provider\npublisher: Pulumi\nrepo_url: https://github.com/opentofu/terraform-provider\n",
	}})

	results, _ := p.Publish([]PackageSpec{dependentSpec("coder")})

	if results[0].Status != "published" {
		t.Errorf("got %q / %q", results[0].Status, results[0].Reason)
	}
}

func TestPublisher_FailsWhenTheBaseProviderCannotBeIdentified(t *testing.T) {
	tests := []struct {
		name    string
		arch    *GitArchaeologist
		wantErr string
	}{
		{"no registry repository", nil, "no registry repository to look up its publisher"},
		{"package not in the registry repository", NewGitArchaeologistWithRepo(failingRepo{}), "cannot look up its publisher in the registry repository"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newDependencyFixture("coder")
			p := publisherWith(f.client, PublishConfig{PublisherMapping: testPublishers})
			p.arch = tt.arch

			results, _ := p.Publish([]PackageSpec{dependentSpec("coder")})

			want := "dependency_unresolvable: terraform-provider@1.0.1: " + tt.wantErr
			if results[0].Status != "failed" || !strings.HasPrefix(results[0].Reason, want) {
				t.Errorf("got %q / %q, want prefix %q", results[0].Status, results[0].Reason, want)
			}
			if f.indexOf("start:coder") >= 0 {
				t.Error("published the dependent without knowing its base provider")
			}
		})
	}
}

func TestPublisher_DependentWaitsForABaseProviderAnotherWorkerIsPublishing(t *testing.T) {
	f := newDependencyFixture("coder")
	p := publisherWith(f.client, PublishConfig{PublisherMapping: testPublishers, Concurrency: 2})
	p.arch = f.serveBaseFromRegistryHistory()
	f.client.OnFunc("POST", basePath, func(*http.Request) *http.Response {
		f.baseStarts.Add(1)
		f.record("start:base")
		time.Sleep(200 * time.Millisecond)
		return response(http.StatusOK, rmtesting.StartPublishResponseJSON("op-base"), nil)
	})
	f.client.OnFunc("GET", "/coder/schema.json", func(*http.Request) *http.Response {
		time.Sleep(50 * time.Millisecond)
		return response(http.StatusOK, schemaWithBase("coder", "2.19.0", "terraform-provider", "1.0.1"), nil)
	})
	base := PackageSpec{
		Source: "pulumi", Publisher: "pulumi", Name: "terraform-provider", Version: "1.0.1",
		SchemaURL: "https://example.com/base/schema.json",
		DocsURL:   "https://example.com/pulumi/pulumi-terraform-provider/v1.0.1/docs/_index.md",
	}

	results, err := p.Publish([]PackageSpec{base, dependentSpec("coder")})
	if err != nil {
		t.Fatal(err)
	}

	for _, r := range results {
		if r.Status != "published" && r.Status != "skipped" {
			t.Errorf("%s: got %q (%s)", r.Package, r.Status, r.Reason)
		}
	}
	if f.baseStarts.Load() != 1 {
		t.Errorf("base provider started %d times, want once", f.baseStarts.Load())
	}
	if f.indexOf("complete:base") < 0 || f.indexOf("complete:base") > f.indexOf("start:coder") {
		t.Errorf("events = %v, want the base provider completed before the dependent starts", f.events)
	}
}

func TestPublisher_BaseProvidersThatNameEachOtherAcrossWorkersFailInsteadOfDeadlocking(t *testing.T) {
	client := rmtesting.NewFakeHTTPClient()
	files := map[string]string{}
	var specs []PackageSpec
	for name, base := range map[string]string{"alpha": "beta", "beta": "alpha"} {
		files["HEAD:themes/default/data/registry/packages/"+name+".yaml"] = "name: " + name + "\npublisher: Pulumi\nversion: v1.0.0\nrepo_url: https://github.com/pulumi/pulumi-" + name + "\n"
		schema := schemaWithBase(name, "1.0.0", base, "1.0.0")
		client.OnFunc("GET", "/"+name+"/schema.json", func(*http.Request) *http.Response {
			time.Sleep(50 * time.Millisecond)
			return response(http.StatusOK, schema, nil)
		})
		client.OnGet("/"+name+"/docs.md", []byte("docs"))
		specs = append(specs, PackageSpec{
			Source: "pulumi", Publisher: "pulumi", Name: name, Version: "1.0.0",
			SchemaURL: "https://example.com/" + name + "/schema.json",
			DocsURL:   "https://example.com/" + name + "/docs.md",
		})
	}
	p := publisherWith(client, PublishConfig{PublisherMapping: testPublishers, Concurrency: 2})
	p.arch = NewGitArchaeologistWithRepo(failingRepo{files: files})

	done := make(chan []PublishResult, 1)
	go func() {
		results, _ := p.Publish(specs)
		done <- results
	}()

	select {
	case results := <-done:
		for _, r := range results {
			if r.Status != "failed" {
				t.Errorf("%s: got %q (%s), want failed", r.Package, r.Status, r.Reason)
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Publish deadlocked on base providers that name each other")
	}
}
