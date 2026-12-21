package registrymirror

import (
	"net/http"
	"testing"
	"time"

	rmtesting "github.com/pulumi/registry-mirror-tools/pkg/registrymirror/testing"
)

func TestNewUpstreamProber_DefaultsConcurrency(t *testing.T) {
	for _, requested := range []int{0, -3} {
		if got := NewUpstreamProber(nil, requested).concurrency; got != 2 {
			t.Errorf("concurrency for %d = %d, want 2", requested, got)
		}
	}
	if got := NewUpstreamProber(nil, 7).concurrency; got != 7 {
		t.Errorf("concurrency = %d, want 7", got)
	}
}

func TestUpstreamProber_SetBackoffKeepsTheLatestDeadline(t *testing.T) {
	p := NewUpstreamProber(nil, 1)
	later := time.Now().Add(2 * time.Hour)

	p.setBackoff(later)
	p.setBackoff(later.Add(-time.Hour))

	if !p.backoffUntil.Equal(later) {
		t.Errorf("backoffUntil = %v, want %v", p.backoffUntil, later)
	}
}

func TestUpstreamProber_WaitForBackoffReturnsImmediatelyWhenNoneIsSet(t *testing.T) {
	p := NewUpstreamProber(nil, 1)
	p.setBackoff(time.Now().Add(-time.Minute))

	start := time.Now()
	p.waitForBackoff()
	if time.Since(start) > time.Second {
		t.Error("waitForBackoff blocked for a deadline in the past")
	}
}

func TestUpstreamProber_RateLimitedProbeLeavesSchemaEmpty(t *testing.T) {
	client := rmtesting.NewFakeHTTPClient()
	client.OnFunc("HEAD", "/pulumi/pulumi-aws/v6.0.0/provider/cmd/pulumi-resource-aws/schema.json", func(*http.Request) *http.Response {
		return response(http.StatusTooManyRequests, "", map[string]string{"X-RateLimit-Reset": "1"})
	})
	p := NewUpstreamProber(NewFetcherWithClient(client, ""), 1)

	results, err := p.ProbeSpecs([]PackageSpec{{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "6.0.0"}}, nil)
	if err != nil || len(results) != 1 {
		t.Fatalf("got %v, %v", results, err)
	}
	if results[0].SchemaURL != "" {
		t.Errorf("SchemaURL = %q, want empty after a rate limit", results[0].SchemaURL)
	}
	if p.backoffUntil.IsZero() {
		t.Error("expected a backoff to be recorded")
	}
}

func TestUpstreamProber_DocsRateLimitRecordsBackoffButKeepsSchema(t *testing.T) {
	client := rmtesting.NewFakeHTTPClient()
	client.On("HEAD", "/pulumi/pulumi-aws/v6.0.0/provider/cmd/pulumi-resource-aws/schema.json", http.StatusOK, nil)
	client.OnFunc("HEAD", "/pulumi/pulumi-aws/v6.0.0/docs/_index.md", func(*http.Request) *http.Response {
		return response(http.StatusTooManyRequests, "", map[string]string{"X-RateLimit-Reset": "1"})
	})
	p := NewUpstreamProber(NewFetcherWithClient(client, ""), 1)

	results, _ := p.ProbeSpecs([]PackageSpec{{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "6.0.0"}}, nil)

	if results[0].SchemaURL == "" || results[0].DocsURL != "" {
		t.Errorf("got schema %q docs %q, want the schema kept and no docs", results[0].SchemaURL, results[0].DocsURL)
	}
	if p.backoffUntil.IsZero() {
		t.Error("expected a backoff to be recorded")
	}
}

func TestUpstreamProber_NoSpecs(t *testing.T) {
	results, err := NewUpstreamProber(nil, 1).ProbeSpecs(nil, nil)
	if results != nil || err != nil {
		t.Errorf("got %v, %v", results, err)
	}
}

func TestUpstreamProber_TransportErrorsFallThroughToTheNextPattern(t *testing.T) {
	p := NewUpstreamProber(NewFetcherWithClient(failingHTTPClient{err: http.ErrHandlerTimeout}, ""), 1)

	if _, err := p.findSchemaURL(PackageSpec{Publisher: "pulumi", Name: "aws", Version: "6.0.0"}); err == nil {
		t.Error("expected schema not found after every pattern failed")
	}
	if got := p.findDocsURL(PackageSpec{Publisher: "pulumi", Name: "aws", Version: "6.0.0"}); got != "" {
		t.Errorf("docs = %q, want empty", got)
	}
}
