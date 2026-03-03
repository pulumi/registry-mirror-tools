package registrymirror

import (
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	rmtesting "github.com/pulumi/registry-mirror-tools/pkg/registrymirror/testing"
)

var publishTestPublishers = PublisherMapping{
	"Pulumi":      "pulumi",
	"Pulumiverse": "pulumiverse",
}

func setupPublishTestDeps() (*rmtesting.FakeGitRepo, *rmtesting.FakeHTTPClient) {
	repo := rmtesting.NewFakeGitRepo()

	repo.AddFile("themes/default/data/registry/packages/testpkg.yaml",
		[]byte(rmtesting.SamplePackageYAML("testpkg", "1.0.0", "Pulumi")))
	repo.AddFile("themes/default/content/registry/packages/testpkg/_index.md",
		[]byte(rmtesting.SampleDocs("testpkg")))

	repo.AddFileVersion("themes/default/data/registry/packages/testpkg.yaml",
		"commit1", []byte(rmtesting.SamplePackageYAML("testpkg", "1.0.0", "Pulumi")))
	repo.AddFileVersion("themes/default/content/registry/packages/testpkg/_index.md",
		"commit1", []byte(rmtesting.SampleDocs("testpkg")))

	httpClient := rmtesting.NewFakeHTTPClient()
	httpClient.OnGet("/pulumi/pulumi-testpkg/v1.0.0/provider/cmd/pulumi-resource-testpkg/schema.json",
		[]byte(rmtesting.SampleSchema("testpkg", "1.0.0")))
	httpClient.OnGet("/pulumi/pulumi-testpkg/v1.0.0/docs/_index.md",
		[]byte(rmtesting.SampleDocs("testpkg")))

	return repo, httpClient
}

func TestPublisher_PublishOne_Success(t *testing.T) {
	repo, httpClient := setupPublishTestDeps()

	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/testpkg/versions", http.StatusOK,
		[]byte(rmtesting.StartPublishResponseJSON("op-123")))
	httpClient.OnPut("/upload/schema*", http.StatusOK, nil)
	httpClient.OnPut("/upload/index*", http.StatusOK, nil)
	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/testpkg/versions/1.0.0/complete", http.StatusOK, nil)

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	arch := NewGitArchaeologistWithRepo(repo)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:              api,
		Arch:             arch,
		Fetcher:          fetcher,
		PublisherMapping: publishTestPublishers,
	})

	spec := PackageSpec{
		Source:    "pulumi",
		Publisher: "pulumi",
		Name:      "testpkg",
		Version:   "1.0.0",
	}

	results, err := publisher.Publish([]PackageSpec{spec})
	if err != nil {
		t.Fatalf("Publish() error = %v", err)
	}

	if len(results) != 1 {
		t.Fatalf("Expected 1 result, got %d", len(results))
	}

	if results[0].Status != "published" {
		t.Errorf("Status = %q, want %q", results[0].Status, "published")
	}
}

func TestPublisher_PublishOne_AlreadyPublished(t *testing.T) {
	repo, httpClient := setupPublishTestDeps()

	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/testpkg/versions", http.StatusConflict, nil)

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	arch := NewGitArchaeologistWithRepo(repo)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:              api,
		Arch:             arch,
		Fetcher:          fetcher,
		PublisherMapping: publishTestPublishers,
	})

	spec := PackageSpec{
		Source:    "pulumi",
		Publisher: "pulumi",
		Name:      "testpkg",
		Version:   "1.0.0",
	}

	results, _ := publisher.Publish([]PackageSpec{spec})

	if results[0].Status != "skipped" {
		t.Errorf("Status = %q, want %q", results[0].Status, "skipped")
	}
	if results[0].Reason != "already_published" {
		t.Errorf("Reason = %q, want %q", results[0].Reason, "already_published")
	}
}

func TestPublisher_PublishOne_DryRun(t *testing.T) {
	repo, httpClient := setupPublishTestDeps()

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	arch := NewGitArchaeologistWithRepo(repo)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:              api,
		Arch:             arch,
		Fetcher:          fetcher,
		PublisherMapping: publishTestPublishers,
		DryRun:           true,
	})

	spec := PackageSpec{
		Source:    "pulumi",
		Publisher: "pulumi",
		Name:      "testpkg",
		Version:   "1.0.0",
	}

	results, _ := publisher.Publish([]PackageSpec{spec})

	if results[0].Status != "dry_run" {
		t.Errorf("Status = %q, want %q", results[0].Status, "dry_run")
	}

	requests := httpClient.Requests()
	for _, req := range requests {
		if req.Method == "POST" {
			t.Errorf("Unexpected POST request in dry run: %s", req.URL.Path)
		}
	}
}

func TestPublisher_PublishOne_VersionNotFound(t *testing.T) {
	repo, httpClient := setupPublishTestDeps()

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	arch := NewGitArchaeologistWithRepo(repo)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:              api,
		Arch:             arch,
		Fetcher:          fetcher,
		PublisherMapping: publishTestPublishers,
	})

	spec := PackageSpec{
		Source:    "pulumi",
		Publisher: "pulumi",
		Name:      "testpkg",
		Version:   "99.0.0",
	}

	results, _ := publisher.Publish([]PackageSpec{spec})

	if results[0].Status != "failed" {
		t.Errorf("Status = %q, want %q", results[0].Status, "failed")
	}
	if results[0].Reason == "" {
		t.Error("Expected non-empty Reason for failed publish")
	}
}

func TestPublisher_PublishOne_SessionDedup(t *testing.T) {
	repo, httpClient := setupPublishTestDeps()

	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/testpkg/versions", http.StatusOK,
		[]byte(rmtesting.StartPublishResponseJSON("op-123")))
	httpClient.OnPut("/upload/schema*", http.StatusOK, nil)
	httpClient.OnPut("/upload/index*", http.StatusOK, nil)
	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/testpkg/versions/1.0.0/complete", http.StatusOK, nil)

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	arch := NewGitArchaeologistWithRepo(repo)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:              api,
		Arch:             arch,
		Fetcher:          fetcher,
		PublisherMapping: publishTestPublishers,
	})

	spec := PackageSpec{
		Source:    "pulumi",
		Publisher: "pulumi",
		Name:      "testpkg",
		Version:   "1.0.0",
	}

	results, _ := publisher.Publish([]PackageSpec{spec, spec})

	if results[0].Status != "published" {
		t.Errorf("First publish: Status = %q, want %q", results[0].Status, "published")
	}
	if results[1].Status != "skipped" {
		t.Errorf("Second publish: Status = %q, want %q", results[1].Status, "skipped")
	}
	if results[1].Reason != "already_published_this_session" {
		t.Errorf("Second publish: Reason = %q, want %q", results[1].Reason, "already_published_this_session")
	}
}

func TestPublisher_PublishOne_DependencyResolution(t *testing.T) {
	repo := rmtesting.NewFakeGitRepo()

	repo.AddFile("themes/default/data/registry/packages/parameterized.yaml",
		[]byte(rmtesting.SamplePackageYAML("parameterized", "1.0.0", "Pulumi")))
	repo.AddFile("themes/default/data/registry/packages/basepkg.yaml",
		[]byte(rmtesting.SamplePackageYAML("basepkg", "2.0.0", "Pulumi")))
	repo.AddFile("themes/default/content/registry/packages/parameterized/_index.md",
		[]byte(rmtesting.SampleDocs("parameterized")))
	repo.AddFile("themes/default/content/registry/packages/basepkg/_index.md",
		[]byte(rmtesting.SampleDocs("basepkg")))

	repo.AddFileVersion("themes/default/data/registry/packages/parameterized.yaml",
		"commit1", []byte(rmtesting.SamplePackageYAML("parameterized", "1.0.0", "Pulumi")))
	repo.AddFileVersion("themes/default/data/registry/packages/basepkg.yaml",
		"commit2", []byte(rmtesting.SamplePackageYAML("basepkg", "2.0.0", "Pulumi")))
	repo.AddFileVersion("themes/default/content/registry/packages/parameterized/_index.md",
		"commit1", []byte(rmtesting.SampleDocs("parameterized")))
	repo.AddFileVersion("themes/default/content/registry/packages/basepkg/_index.md",
		"commit2", []byte(rmtesting.SampleDocs("basepkg")))

	httpClient := rmtesting.NewFakeHTTPClient()

	httpClient.OnGet("/pulumi/pulumi-parameterized/v1.0.0/provider/cmd/pulumi-resource-parameterized/schema.json",
		[]byte(rmtesting.SampleParameterizedSchema("parameterized", "1.0.0", "basepkg", "2.0.0")))
	httpClient.OnGet("/pulumi/pulumi-parameterized/v1.0.0/docs/_index.md",
		[]byte(rmtesting.SampleDocs("parameterized")))

	httpClient.OnGet("/pulumi/pulumi-basepkg/v2.0.0/provider/cmd/pulumi-resource-basepkg/schema.json",
		[]byte(rmtesting.SampleSchema("basepkg", "2.0.0")))
	httpClient.OnGet("/pulumi/pulumi-basepkg/v2.0.0/docs/_index.md",
		[]byte(rmtesting.SampleDocs("basepkg")))

	httpClient.OnGetStatus("/api/registry/packages/pulumi/pulumi/basepkg/versions/2.0.0", http.StatusNotFound, nil)

	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/basepkg/versions", http.StatusOK,
		[]byte(rmtesting.StartPublishResponseJSON("op-base")))
	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/parameterized/versions", http.StatusOK,
		[]byte(rmtesting.StartPublishResponseJSON("op-param")))
	httpClient.OnPut("/upload/*", http.StatusOK, nil)
	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/basepkg/versions/2.0.0/complete", http.StatusOK, nil)
	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/parameterized/versions/1.0.0/complete", http.StatusOK, nil)

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	arch := NewGitArchaeologistWithRepo(repo)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:              api,
		Arch:             arch,
		Fetcher:          fetcher,
		PublisherMapping: publishTestPublishers,
	})

	spec := PackageSpec{
		Source:    "pulumi",
		Publisher: "pulumi",
		Name:      "parameterized",
		Version:   "1.0.0",
	}

	results, _ := publisher.Publish([]PackageSpec{spec})

	if results[0].Status != "published" {
		t.Errorf("Status = %q, want %q", results[0].Status, "published")
	}

	if len(results[0].ResolvedDeps) != 1 {
		t.Errorf("ResolvedDeps = %v, want 1 dependency", results[0].ResolvedDeps)
	}
}

func TestPublisher_PublishOne_MaxDepthExceeded(t *testing.T) {
	repo := rmtesting.NewFakeGitRepo()

	repo.AddFile("themes/default/data/registry/packages/level0.yaml",
		[]byte(rmtesting.SamplePackageYAML("level0", "1.0.0", "Pulumi")))
	repo.AddFile("themes/default/data/registry/packages/level1.yaml",
		[]byte(rmtesting.SamplePackageYAML("level1", "1.0.0", "Pulumi")))
	repo.AddFile("themes/default/content/registry/packages/level0/_index.md",
		[]byte(rmtesting.SampleDocs("level0")))
	repo.AddFile("themes/default/content/registry/packages/level1/_index.md",
		[]byte(rmtesting.SampleDocs("level1")))

	repo.AddFileVersion("themes/default/data/registry/packages/level0.yaml",
		"commit0", []byte(rmtesting.SamplePackageYAML("level0", "1.0.0", "Pulumi")))
	repo.AddFileVersion("themes/default/data/registry/packages/level1.yaml",
		"commit1", []byte(rmtesting.SamplePackageYAML("level1", "1.0.0", "Pulumi")))
	repo.AddFileVersion("themes/default/content/registry/packages/level0/_index.md",
		"commit0", []byte(rmtesting.SampleDocs("level0")))
	repo.AddFileVersion("themes/default/content/registry/packages/level1/_index.md",
		"commit1", []byte(rmtesting.SampleDocs("level1")))

	httpClient := rmtesting.NewFakeHTTPClient()

	httpClient.OnGet("/pulumi/pulumi-level0/v1.0.0/provider/cmd/pulumi-resource-level0/schema.json",
		[]byte(rmtesting.SampleParameterizedSchema("level0", "1.0.0", "level1", "1.0.0")))
	httpClient.OnGet("/pulumi/pulumi-level0/v1.0.0/docs/_index.md",
		[]byte(rmtesting.SampleDocs("level0")))

	httpClient.OnGetStatus("/api/registry/packages/pulumi/pulumi/level1/versions/1.0.0", http.StatusNotFound, nil)

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	arch := NewGitArchaeologistWithRepo(repo)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:                api,
		Arch:               arch,
		Fetcher:            fetcher,
		PublisherMapping:   publishTestPublishers,
		MaxDependencyDepth: 1,
	})

	spec := PackageSpec{
		Source:    "pulumi",
		Publisher: "pulumi",
		Name:      "level0",
		Version:   "1.0.0",
	}

	results, _ := publisher.Publish([]PackageSpec{spec})

	if results[0].Status != "failed" {
		t.Errorf("Status = %q, want %q", results[0].Status, "failed")
	}
	if !strings.Contains(results[0].Reason, "dependency_failed") {
		t.Errorf("Reason = %q, want to contain %q", results[0].Reason, "dependency_failed")
	}
}

func TestPublisher_UploadWithRetry_Success(t *testing.T) {
	repo, httpClient := setupPublishTestDeps()

	callCount := 0
	httpClient.OnFunc("POST", "/api/registry/packages/pulumi/pulumi/testpkg/versions", func(req *http.Request) *http.Response {
		callCount++
		if callCount < 2 {
			return &http.Response{
				StatusCode: http.StatusInternalServerError,
				Body:       http.NoBody,
			}
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       stringBody(rmtesting.StartPublishResponseJSON("op-123")),
		}
	})
	httpClient.OnPut("/upload/*", http.StatusOK, nil)
	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/testpkg/versions/1.0.0/complete", http.StatusOK, nil)

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	arch := NewGitArchaeologistWithRepo(repo)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:              api,
		Arch:             arch,
		Fetcher:          fetcher,
		PublisherMapping: publishTestPublishers,
		MaxRetries:       3,
	})

	spec := PackageSpec{
		Source:    "pulumi",
		Publisher: "pulumi",
		Name:      "testpkg",
		Version:   "1.0.0",
	}

	results, _ := publisher.Publish([]PackageSpec{spec})

	if results[0].Status != "published" {
		t.Errorf("Status = %q, want %q", results[0].Status, "published")
	}
	if callCount != 2 {
		t.Errorf("Expected 2 POST attempts, got %d", callCount)
	}
}

func TestPublisher_UploadWithRetry_NoRetryOnConflict(t *testing.T) {
	repo, httpClient := setupPublishTestDeps()

	callCount := 0
	httpClient.OnFunc("POST", "/api/registry/packages/pulumi/pulumi/testpkg/versions", func(req *http.Request) *http.Response {
		callCount++
		return &http.Response{
			StatusCode: http.StatusConflict,
			Body:       http.NoBody,
		}
	})

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	arch := NewGitArchaeologistWithRepo(repo)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:              api,
		Arch:             arch,
		Fetcher:          fetcher,
		PublisherMapping: publishTestPublishers,
		MaxRetries:       3,
	})

	spec := PackageSpec{
		Source:    "pulumi",
		Publisher: "pulumi",
		Name:      "testpkg",
		Version:   "1.0.0",
	}

	results, _ := publisher.Publish([]PackageSpec{spec})

	if results[0].Status != "skipped" {
		t.Errorf("Status = %q, want %q", results[0].Status, "skipped")
	}
	if callCount != 1 {
		t.Errorf("Expected 1 POST attempt (no retry on conflict), got %d", callCount)
	}
}

func TestPublisher_Progress(t *testing.T) {
	repo, httpClient := setupPublishTestDeps()

	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/testpkg/versions", http.StatusOK,
		[]byte(rmtesting.StartPublishResponseJSON("op-123")))
	httpClient.OnPut("/upload/*", http.StatusOK, nil)
	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/testpkg/versions/1.0.0/complete", http.StatusOK, nil)

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	arch := NewGitArchaeologistWithRepo(repo)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:              api,
		Arch:             arch,
		Fetcher:          fetcher,
		PublisherMapping: publishTestPublishers,
	})

	spec := PackageSpec{
		Source:    "pulumi",
		Publisher: "pulumi",
		Name:      "testpkg",
		Version:   "1.0.0",
	}

	var progressCalls int
	var beforeCalls, afterCalls int
	progress := func(current, total int, spec PackageSpec, result *PublishResult) {
		progressCalls++
		if result == nil {
			beforeCalls++
		} else {
			afterCalls++
		}
	}

	_, _ = publisher.PublishWithProgress([]PackageSpec{spec}, progress)

	if progressCalls != 2 {
		t.Errorf("Progress called %d times, want 2", progressCalls)
	}
	if beforeCalls != 1 || afterCalls != 1 {
		t.Errorf("Before=%d, After=%d, want 1,1", beforeCalls, afterCalls)
	}
}

func stringBody(s string) io.ReadCloser {
	return io.NopCloser(strings.NewReader(s))
}

func TestInterleaveByPackage(t *testing.T) {
	specs := []PackageSpec{
		{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "1.0.0"},
		{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "2.0.0"},
		{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "3.0.0"},
		{Source: "pulumi", Publisher: "pulumi", Name: "gcp", Version: "1.0.0"},
		{Source: "pulumi", Publisher: "pulumi", Name: "gcp", Version: "2.0.0"},
		{Source: "pulumi", Publisher: "pulumi", Name: "azure", Version: "1.0.0"},
	}

	order := interleaveByPackage(specs)

	expected := []int{0, 3, 5, 1, 4, 2}
	if len(order) != len(expected) {
		t.Fatalf("len(order) = %d, want %d", len(order), len(expected))
	}
	for i, idx := range order {
		if idx != expected[i] {
			t.Errorf("order[%d] = %d, want %d", i, idx, expected[i])
		}
	}
}

func setupMultiPackageTestDeps() (*rmtesting.FakeGitRepo, *rmtesting.FakeHTTPClient) {
	repo := rmtesting.NewFakeGitRepo()
	httpClient := rmtesting.NewFakeHTTPClient()

	for i := 1; i <= 5; i++ {
		name := "pkg" + string(rune('0'+i))
		version := "1.0.0"

		repo.AddFile("themes/default/data/registry/packages/"+name+".yaml",
			[]byte(rmtesting.SamplePackageYAML(name, version, "Pulumi")))
		repo.AddFile("themes/default/content/registry/packages/"+name+"/_index.md",
			[]byte(rmtesting.SampleDocs(name)))

		repo.AddFileVersion("themes/default/data/registry/packages/"+name+".yaml",
			"commit"+name, []byte(rmtesting.SamplePackageYAML(name, version, "Pulumi")))
		repo.AddFileVersion("themes/default/content/registry/packages/"+name+"/_index.md",
			"commit"+name, []byte(rmtesting.SampleDocs(name)))

		httpClient.OnGet("/pulumi/pulumi-"+name+"/v"+version+"/provider/cmd/pulumi-resource-"+name+"/schema.json",
			[]byte(rmtesting.SampleSchema(name, version)))
		httpClient.OnGet("/pulumi/pulumi-"+name+"/v"+version+"/docs/_index.md",
			[]byte(rmtesting.SampleDocs(name)))

		httpClient.OnPost("/api/registry/packages/pulumi/pulumi/"+name+"/versions", http.StatusOK,
			[]byte(rmtesting.StartPublishResponseJSON("op-"+name)))
		httpClient.OnPost("/api/registry/packages/pulumi/pulumi/"+name+"/versions/"+version+"/complete", http.StatusOK, nil)
	}
	httpClient.OnPut("/upload/*", http.StatusOK, nil)

	return repo, httpClient
}

func TestPublisher_PublishParallel(t *testing.T) {
	repo, httpClient := setupMultiPackageTestDeps()

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	arch := NewGitArchaeologistWithRepo(repo)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:              api,
		Arch:             arch,
		Fetcher:          fetcher,
		PublisherMapping: publishTestPublishers,
		Concurrency:      3,
	})

	var specs []PackageSpec
	for i := 1; i <= 5; i++ {
		specs = append(specs, PackageSpec{
			Source:    "pulumi",
			Publisher: "pulumi",
			Name:      "pkg" + string(rune('0'+i)),
			Version:   "1.0.0",
		})
	}

	results, err := publisher.Publish(specs)
	if err != nil {
		t.Fatalf("Publish() error = %v", err)
	}

	if len(results) != 5 {
		t.Fatalf("Expected 5 results, got %d", len(results))
	}

	for i, result := range results {
		if result.Status != "published" {
			t.Errorf("Result %d: Status = %q, want %q", i, result.Status, "published")
		}
	}
}

func TestPublisher_PublishParallel_SessionDedup(t *testing.T) {
	repo, httpClient := setupMultiPackageTestDeps()

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	arch := NewGitArchaeologistWithRepo(repo)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:              api,
		Arch:             arch,
		Fetcher:          fetcher,
		PublisherMapping: publishTestPublishers,
		Concurrency:      2,
	})

	spec := PackageSpec{
		Source:    "pulumi",
		Publisher: "pulumi",
		Name:      "pkg1",
		Version:   "1.0.0",
	}

	results, err := publisher.Publish([]PackageSpec{spec, spec, spec})
	if err != nil {
		t.Fatalf("Publish() error = %v", err)
	}

	published := 0
	skipped := 0
	for _, result := range results {
		switch result.Status {
		case "published":
			published++
		case "skipped":
			skipped++
		}
	}

	if published != 1 {
		t.Errorf("Expected 1 published, got %d", published)
	}
	if skipped != 2 {
		t.Errorf("Expected 2 skipped, got %d", skipped)
	}
}

func TestPublisher_PublishParallel_Progress(t *testing.T) {
	repo, httpClient := setupMultiPackageTestDeps()

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	arch := NewGitArchaeologistWithRepo(repo)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:              api,
		Arch:             arch,
		Fetcher:          fetcher,
		PublisherMapping: publishTestPublishers,
		Concurrency:      2,
	})

	var specs []PackageSpec
	for i := 1; i <= 3; i++ {
		specs = append(specs, PackageSpec{
			Source:    "pulumi",
			Publisher: "pulumi",
			Name:      "pkg" + string(rune('0'+i)),
			Version:   "1.0.0",
		})
	}

	var mu sync.Mutex
	beforeCalls := 0
	afterCalls := 0
	progress := func(current, total int, spec PackageSpec, result *PublishResult) {
		mu.Lock()
		if result == nil {
			beforeCalls++
		} else {
			afterCalls++
		}
		mu.Unlock()
	}

	_, err := publisher.PublishWithProgress(specs, progress)
	if err != nil {
		t.Fatalf("PublishWithProgress() error = %v", err)
	}

	if beforeCalls != 3 {
		t.Errorf("Before calls = %d, want 3", beforeCalls)
	}
	if afterCalls != 3 {
		t.Errorf("After calls = %d, want 3", afterCalls)
	}
}
