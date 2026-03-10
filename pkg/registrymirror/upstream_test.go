package registrymirror

import (
	"net/http"
	"testing"

	rmtesting "github.com/pulumi/registry-mirror-tools/pkg/registrymirror/testing"
)

func TestUpstreamProberFindSchemaURL(t *testing.T) {
	tests := []struct {
		name      string
		spec      PackageSpec
		available []string
		wantURL   string
		wantErr   bool
	}{
		{
			name: "finds schema in standard location",
			spec: PackageSpec{
				Source:    "pulumi",
				Publisher: "pulumi",
				Name:      "aws",
				Version:   "6.0.0",
			},
			available: []string{
				"/pulumi/pulumi-aws/v6.0.0/provider/cmd/pulumi-resource-aws/schema.json",
			},
			wantURL: "https://raw.githubusercontent.com/pulumi/pulumi-aws/v6.0.0/provider/cmd/pulumi-resource-aws/schema.json",
		},
		{
			name: "finds yaml schema when json not available",
			spec: PackageSpec{
				Source:    "pulumi",
				Publisher: "pulumi",
				Name:      "random",
				Version:   "4.0.0",
			},
			available: []string{
				"/pulumi/pulumi-random/v4.0.0/provider/cmd/pulumi-resource-random/schema.yaml",
			},
			wantURL: "https://raw.githubusercontent.com/pulumi/pulumi-random/v4.0.0/provider/cmd/pulumi-resource-random/schema.yaml",
		},
		{
			name: "finds root schema for component packages",
			spec: PackageSpec{
				Source:    "pulumi",
				Publisher: "pulumi",
				Name:      "awsx",
				Version:   "2.0.0",
			},
			available: []string{
				"/pulumi/pulumi-awsx/v2.0.0/schema.json",
			},
			wantURL: "https://raw.githubusercontent.com/pulumi/pulumi-awsx/v2.0.0/schema.json",
		},
		{
			name: "falls back to root schema",
			spec: PackageSpec{
				Source:    "pulumi",
				Publisher: "pulumi",
				Name:      "xyz",
				Version:   "1.0.0",
			},
			available: []string{
				"/pulumi/pulumi-xyz/v1.0.0/schema.json",
			},
			wantURL: "https://raw.githubusercontent.com/pulumi/pulumi-xyz/v1.0.0/schema.json",
		},
		{
			name: "uses pulumiverse org",
			spec: PackageSpec{
				Source:    "pulumi",
				Publisher: "pulumiverse",
				Name:      "vercel",
				Version:   "1.0.0",
			},
			available: []string{
				"/pulumiverse/pulumi-vercel/v1.0.0/provider/cmd/pulumi-resource-vercel/schema.json",
			},
			wantURL: "https://raw.githubusercontent.com/pulumiverse/pulumi-vercel/v1.0.0/provider/cmd/pulumi-resource-vercel/schema.json",
		},
		{
			name: "adds v prefix to version",
			spec: PackageSpec{
				Source:    "pulumi",
				Publisher: "pulumi",
				Name:      "test",
				Version:   "1.0.0",
			},
			available: []string{
				"/pulumi/pulumi-test/v1.0.0/provider/cmd/pulumi-resource-test/schema.json",
			},
			wantURL: "https://raw.githubusercontent.com/pulumi/pulumi-test/v1.0.0/provider/cmd/pulumi-resource-test/schema.json",
		},
		{
			name: "preserves v prefix",
			spec: PackageSpec{
				Source:    "pulumi",
				Publisher: "pulumi",
				Name:      "test",
				Version:   "v1.0.0",
			},
			available: []string{
				"/pulumi/pulumi-test/v1.0.0/provider/cmd/pulumi-resource-test/schema.json",
			},
			wantURL: "https://raw.githubusercontent.com/pulumi/pulumi-test/v1.0.0/provider/cmd/pulumi-resource-test/schema.json",
		},
		{
			name: "returns error when schema not found",
			spec: PackageSpec{
				Source:    "pulumi",
				Publisher: "pulumi",
				Name:      "missing",
				Version:   "1.0.0",
			},
			available: []string{},
			wantErr:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			httpClient := rmtesting.NewFakeHTTPClient()
			for _, path := range tt.available {
				httpClient.On("HEAD", path, http.StatusOK, nil)
			}

			fetcher := NewFetcherWithClient(httpClient, "")
			prober := NewUpstreamProber(fetcher, 1)

			url, err := prober.findSchemaURL(tt.spec)

			if (err != nil) != tt.wantErr {
				t.Errorf("findSchemaURL() error = %v, wantErr %v", err, tt.wantErr)
				return
			}

			if url != tt.wantURL {
				t.Errorf("findSchemaURL() = %q, want %q", url, tt.wantURL)
			}
		})
	}
}

func TestUpstreamProberFindDocsURL(t *testing.T) {
	tests := []struct {
		name      string
		spec      PackageSpec
		available bool
		wantURL   string
	}{
		{
			name: "finds docs when available",
			spec: PackageSpec{
				Source:    "pulumi",
				Publisher: "pulumi",
				Name:      "aws",
				Version:   "6.0.0",
			},
			available: true,
			wantURL:   "https://raw.githubusercontent.com/pulumi/pulumi-aws/v6.0.0/docs/_index.md",
		},
		{
			name: "returns empty when docs not found",
			spec: PackageSpec{
				Source:    "pulumi",
				Publisher: "pulumi",
				Name:      "nodocs",
				Version:   "1.0.0",
			},
			available: false,
			wantURL:   "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			httpClient := rmtesting.NewFakeHTTPClient()
			if tt.available {
				path := "/" + tt.spec.Publisher + "/pulumi-" + tt.spec.Name + "/v" + tt.spec.Version + "/docs/_index.md"
				httpClient.On("HEAD", path, http.StatusOK, nil)
			}

			fetcher := NewFetcherWithClient(httpClient, "")
			prober := NewUpstreamProber(fetcher, 1)

			url := prober.findDocsURL(tt.spec)

			if url != tt.wantURL {
				t.Errorf("findDocsURL() = %q, want %q", url, tt.wantURL)
			}
		})
	}
}

func TestUpstreamProberProbeSpecs(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	httpClient.On("HEAD", "/pulumi/pulumi-aws/v6.0.0/provider/cmd/pulumi-resource-aws/schema.json", http.StatusOK, nil)
	httpClient.On("HEAD", "/pulumi/pulumi-aws/v6.0.0/docs/_index.md", http.StatusOK, nil)
	httpClient.On("HEAD", "/pulumi/pulumi-random/v4.0.0/provider/cmd/pulumi-resource-random/schema.json", http.StatusOK, nil)
	httpClient.On("HEAD", "/pulumi/pulumi-random/v4.0.0/docs/_index.md", http.StatusNotFound, nil)

	fetcher := NewFetcherWithClient(httpClient, "")
	prober := NewUpstreamProber(fetcher, 2)

	specs := []PackageSpec{
		{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "6.0.0"},
		{Source: "pulumi", Publisher: "pulumi", Name: "random", Version: "4.0.0"},
	}

	var progressCalls int
	results, err := prober.ProbeSpecs(specs, func(current, total int) {
		progressCalls++
	})

	if err != nil {
		t.Fatalf("ProbeSpecs() error = %v", err)
	}

	if len(results) != 2 {
		t.Fatalf("ProbeSpecs() returned %d results, want 2", len(results))
	}

	if progressCalls != 2 {
		t.Errorf("progress called %d times, want 2", progressCalls)
	}

	awsSpec := results[0]
	if awsSpec.SchemaURL == "" {
		t.Error("aws SchemaURL is empty")
	}
	if awsSpec.DocsURL == "" {
		t.Error("aws DocsURL is empty")
	}

	randomSpec := results[1]
	if randomSpec.SchemaURL == "" {
		t.Error("random SchemaURL is empty")
	}
	if randomSpec.DocsURL != "" {
		t.Errorf("random DocsURL = %q, want empty", randomSpec.DocsURL)
	}
}

func TestUpstreamProberResolveOrg(t *testing.T) {
	prober := NewUpstreamProber(nil, 1)

	tests := []struct {
		publisher string
		wantOrg   string
	}{
		{"pulumi", "pulumi"},
		{"pulumiverse", "pulumiverse"},
		{"customorg", "customorg"},
	}

	for _, tt := range tests {
		t.Run(tt.publisher, func(t *testing.T) {
			org := prober.resolveOrg(tt.publisher)
			if org != tt.wantOrg {
				t.Errorf("resolveOrg(%q) = %q, want %q", tt.publisher, org, tt.wantOrg)
			}
		})
	}
}
