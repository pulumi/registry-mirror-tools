package registrymirror

import (
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	rmtesting "github.com/pulumi/registry-mirror-tools/pkg/registrymirror/testing"
)

func setupPublishTestDeps() *rmtesting.FakeHTTPClient {
	httpClient := rmtesting.NewFakeHTTPClient()
	httpClient.OnGet("/pulumi/pulumi-testpkg/v1.0.0/provider/cmd/pulumi-resource-testpkg/schema.json",
		[]byte(rmtesting.SampleSchema("testpkg", "1.0.0")))
	httpClient.OnGet("/pulumi/pulumi-testpkg/v1.0.0/docs/_index.md",
		[]byte(rmtesting.SampleDocs("testpkg")))

	return httpClient
}

func testSpec() PackageSpec {
	return PackageSpec{
		Source:    "pulumi",
		Publisher: "pulumi",
		Name:      "testpkg",
		Version:   "1.0.0",
		SchemaURL: "https://raw.githubusercontent.com/pulumi/pulumi-testpkg/v1.0.0/provider/cmd/pulumi-resource-testpkg/schema.json",
		DocsURL:   "https://raw.githubusercontent.com/pulumi/pulumi-testpkg/v1.0.0/docs/_index.md",
	}
}

func TestPublisher_PublishOne_Success(t *testing.T) {
	httpClient := setupPublishTestDeps()

	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/testpkg/versions", http.StatusOK,
		[]byte(rmtesting.StartPublishResponseJSON("op-123")))
	httpClient.OnPut("/upload/schema*", http.StatusOK, nil)
	httpClient.OnPut("/upload/index*", http.StatusOK, nil)
	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/testpkg/versions/1.0.0/complete", http.StatusOK, nil)

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:     api,
		Fetcher: fetcher,
	})

	spec := testSpec()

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

// TestPublisher_PublishOne_SanitizesDocsBeforeUpload guards the wiring: docs
// fetched with a malformed Hugo shortcode delimiter must be repaired before they
// are uploaded to the mirror, so downstream consumers (resourcedocsgen, the
// pulumi/registry Hugo build) never receive "{{ <" / "{{ %".
func TestPublisher_PublishOne_SanitizesDocsBeforeUpload(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	httpClient.OnGet("/pulumi/pulumi-testpkg/v1.0.0/provider/cmd/pulumi-resource-testpkg/schema.json",
		[]byte(rmtesting.SampleSchema("testpkg", "1.0.0")))
	// Upstream docs arrive with malformed delimiters (the megaport failure mode).
	malformedDocs := "---\ntitle: testpkg Provider\n---\n\n" +
		"{{ < chooser language \"typescript\" >}}\n" +
		"{{ % choosable language typescript %}}\n"
	httpClient.OnGet("/pulumi/pulumi-testpkg/v1.0.0/docs/_index.md", []byte(malformedDocs))

	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/testpkg/versions", http.StatusOK,
		[]byte(rmtesting.StartPublishResponseJSON("op-123")))
	httpClient.OnPut("/upload/schema*", http.StatusOK, nil)

	var uploadedDocs []byte
	httpClient.OnFunc("PUT", "/upload/index*", func(req *http.Request) *http.Response {
		uploadedDocs, _ = io.ReadAll(req.Body)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("")),
			Header:     make(http.Header),
		}
	})
	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/testpkg/versions/1.0.0/complete", http.StatusOK, nil)

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	fetcher := NewFetcherWithClient(httpClient, "")
	publisher := NewPublisher(PublishConfig{API: api, Fetcher: fetcher})

	results, err := publisher.Publish([]PackageSpec{testSpec()})
	if err != nil {
		t.Fatalf("Publish() error = %v", err)
	}
	if results[0].Status != "published" {
		t.Fatalf("Status = %q, want published (reason: %s)", results[0].Status, results[0].Reason)
	}

	got := string(uploadedDocs)
	if strings.Contains(got, "{{ <") || strings.Contains(got, "{{ %") {
		t.Errorf("uploaded docs still contain malformed delimiters:\n%q", got)
	}
	if !strings.Contains(got, "{{< chooser") || !strings.Contains(got, "{{% choosable") {
		t.Errorf("uploaded docs missing repaired delimiters:\n%q", got)
	}
}

func TestPublisher_PublishOne_MissingSchemaURL(t *testing.T) {
	httpClient := setupPublishTestDeps()

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:     api,
		Fetcher: fetcher,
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
	if results[0].Reason != "no_schema_url" {
		t.Errorf("Reason = %q, want %q", results[0].Reason, "no_schema_url")
	}
}

func TestPublisher_PublishOne_AlreadyPublished(t *testing.T) {
	httpClient := setupPublishTestDeps()

	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/testpkg/versions", http.StatusConflict, nil)

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:     api,
		Fetcher: fetcher,
	})

	spec := testSpec()

	results, _ := publisher.Publish([]PackageSpec{spec})

	if results[0].Status != "skipped" {
		t.Errorf("Status = %q, want %q", results[0].Status, "skipped")
	}
	if results[0].Reason != "already_published" {
		t.Errorf("Reason = %q, want %q", results[0].Reason, "already_published")
	}
}

func TestPublisher_PublishOne_DryRun(t *testing.T) {
	httpClient := setupPublishTestDeps()

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:     api,
		Fetcher: fetcher,
		DryRun:  true,
	})

	spec := testSpec()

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

func TestPublisher_PublishOne_SessionDedup(t *testing.T) {
	httpClient := setupPublishTestDeps()

	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/testpkg/versions", http.StatusOK,
		[]byte(rmtesting.StartPublishResponseJSON("op-123")))
	httpClient.OnPut("/upload/schema*", http.StatusOK, nil)
	httpClient.OnPut("/upload/index*", http.StatusOK, nil)
	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/testpkg/versions/1.0.0/complete", http.StatusOK, nil)

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:     api,
		Fetcher: fetcher,
	})

	spec := testSpec()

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

func TestPublisher_UploadWithRetry_Success(t *testing.T) {
	httpClient := setupPublishTestDeps()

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
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:        api,
		Fetcher:    fetcher,
		MaxRetries: 3,
	})

	spec := testSpec()

	results, _ := publisher.Publish([]PackageSpec{spec})

	if results[0].Status != "published" {
		t.Errorf("Status = %q, want %q", results[0].Status, "published")
	}
	if callCount != 2 {
		t.Errorf("Expected 2 POST attempts, got %d", callCount)
	}
}

func TestPublisher_UploadWithRetry_NoRetryOnConflict(t *testing.T) {
	httpClient := setupPublishTestDeps()

	callCount := 0
	httpClient.OnFunc("POST", "/api/registry/packages/pulumi/pulumi/testpkg/versions", func(req *http.Request) *http.Response {
		callCount++
		return &http.Response{
			StatusCode: http.StatusConflict,
			Body:       http.NoBody,
		}
	})

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:        api,
		Fetcher:    fetcher,
		MaxRetries: 3,
	})

	spec := testSpec()

	results, _ := publisher.Publish([]PackageSpec{spec})

	if results[0].Status != "skipped" {
		t.Errorf("Status = %q, want %q", results[0].Status, "skipped")
	}
	if callCount != 1 {
		t.Errorf("Expected 1 POST attempt (no retry on conflict), got %d", callCount)
	}
}

func TestPublisher_PublishWithPublishedAt(t *testing.T) {
	httpClient := setupPublishTestDeps()

	var capturedBody []byte
	httpClient.OnFunc("POST", "/api/registry/packages/pulumi/pulumi/testpkg/versions", func(req *http.Request) *http.Response {
		capturedBody, _ = io.ReadAll(req.Body)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       stringBody(rmtesting.StartPublishResponseJSON("op-123")),
		}
	})
	httpClient.OnPut("/upload/*", http.StatusOK, nil)
	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/testpkg/versions/1.0.0/complete", http.StatusOK, nil)

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:     api,
		Fetcher: fetcher,
	})

	publishedAt := int64(1700000000)
	spec := testSpec()
	spec.PublishedAt = &publishedAt

	results, err := publisher.Publish([]PackageSpec{spec})
	if err != nil {
		t.Fatalf("Publish() error = %v", err)
	}

	if results[0].Status != "published" {
		t.Errorf("Status = %q, want %q", results[0].Status, "published")
	}

	if !strings.Contains(string(capturedBody), `"publishedAt":"2023-11-14T22:13:20Z"`) {
		t.Errorf("Request body does not contain publishedAt in ISO format: %s", string(capturedBody))
	}
}

func TestPublisher_Progress(t *testing.T) {
	httpClient := setupPublishTestDeps()

	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/testpkg/versions", http.StatusOK,
		[]byte(rmtesting.StartPublishResponseJSON("op-123")))
	httpClient.OnPut("/upload/*", http.StatusOK, nil)
	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/testpkg/versions/1.0.0/complete", http.StatusOK, nil)

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:     api,
		Fetcher: fetcher,
	})

	spec := testSpec()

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

func setupMultiPackageTestDeps() *rmtesting.FakeHTTPClient {
	httpClient := rmtesting.NewFakeHTTPClient()

	for i := 1; i <= 5; i++ {
		name := "pkg" + string(rune('0'+i))
		version := "1.0.0"

		httpClient.OnGet("/pulumi/pulumi-"+name+"/v"+version+"/provider/cmd/pulumi-resource-"+name+"/schema.json",
			[]byte(rmtesting.SampleSchema(name, version)))
		httpClient.OnGet("/pulumi/pulumi-"+name+"/v"+version+"/docs/_index.md",
			[]byte(rmtesting.SampleDocs(name)))

		httpClient.OnPost("/api/registry/packages/pulumi/pulumi/"+name+"/versions", http.StatusOK,
			[]byte(rmtesting.StartPublishResponseJSON("op-"+name)))
		httpClient.OnPost("/api/registry/packages/pulumi/pulumi/"+name+"/versions/"+version+"/complete", http.StatusOK, nil)
	}
	httpClient.OnPut("/upload/*", http.StatusOK, nil)

	return httpClient
}

func multiPackageSpec(name string) PackageSpec {
	return PackageSpec{
		Source:    "pulumi",
		Publisher: "pulumi",
		Name:      name,
		Version:   "1.0.0",
		SchemaURL: "https://raw.githubusercontent.com/pulumi/pulumi-" + name + "/v1.0.0/provider/cmd/pulumi-resource-" + name + "/schema.json",
		DocsURL:   "https://raw.githubusercontent.com/pulumi/pulumi-" + name + "/v1.0.0/docs/_index.md",
	}
}

func TestPublisher_PublishParallel(t *testing.T) {
	httpClient := setupMultiPackageTestDeps()

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:         api,
		Fetcher:     fetcher,
		Concurrency: 3,
	})

	var specs []PackageSpec
	for i := 1; i <= 5; i++ {
		specs = append(specs, multiPackageSpec("pkg"+string(rune('0'+i))))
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
	httpClient := setupMultiPackageTestDeps()

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:         api,
		Fetcher:     fetcher,
		Concurrency: 2,
	})

	spec := multiPackageSpec("pkg1")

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
	httpClient := setupMultiPackageTestDeps()

	api := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)
	fetcher := NewFetcherWithClient(httpClient, "")

	publisher := NewPublisher(PublishConfig{
		API:         api,
		Fetcher:     fetcher,
		Concurrency: 2,
	})

	var specs []PackageSpec
	for i := 1; i <= 3; i++ {
		specs = append(specs, multiPackageSpec("pkg"+string(rune('0'+i))))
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
