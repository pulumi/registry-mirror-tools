package registrymirror

import (
	"net/http"
	"sort"
	"testing"

	rmtesting "github.com/pulumi/registry-mirror-tools/pkg/registrymirror/testing"
)

func TestAPIPublishedVersionsCache_StatsAndVersions(t *testing.T) {
	client := rmtesting.NewFakeHTTPClient()
	client.OnGet("/api/registry/packages/pulumi/pulumi/aws/versions", []byte(`{"packages":[{"version":"v6.0.0"},{"version":"5.0.0"}]}`))
	client.OnGet("/api/registry/packages/pulumi/pulumi/gcp/versions", []byte(`{"packages":[{"version":"7.0.0"}]}`))
	cache := NewAPIPublishedVersionsCache(NewAPIClientWithHTTPClient("https://api.example.com", "t", client))

	if pkgs, vers := cache.CacheStats(); pkgs != 0 || vers != 0 {
		t.Errorf("empty cache stats = %d, %d", pkgs, vers)
	}

	aws := PackageSpec{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "6.0.0"}
	published, err := cache.IsPublished(aws)
	if err != nil || !published {
		t.Fatalf("IsPublished(aws 6.0.0) = %v, %v, want true with the v prefix normalized", published, err)
	}

	aws.Version = "4.0.0"
	if published, _ := cache.IsPublished(aws); published {
		t.Error("IsPublished(aws 4.0.0) = true, want false")
	}

	if _, err := cache.IsPublished(PackageSpec{Source: "pulumi", Publisher: "pulumi", Name: "gcp", Version: "7.0.0"}); err != nil {
		t.Fatal(err)
	}

	if pkgs, vers := cache.CacheStats(); pkgs != 2 || vers != 3 {
		t.Errorf("stats = %d packages, %d versions, want 2 and 3", pkgs, vers)
	}

	versions := cache.VersionsForPackage("pulumi", "pulumi", "aws")
	sort.Strings(versions)
	if len(versions) != 2 || versions[0] != "5.0.0" || versions[1] != "6.0.0" {
		t.Errorf("VersionsForPackage = %v", versions)
	}
	if got := cache.VersionsForPackage("pulumi", "pulumi", "unknown"); len(got) != 0 {
		t.Errorf("VersionsForPackage(unknown) = %v", got)
	}

	requests := len(client.Requests())
	_, _ = cache.IsPublished(aws)
	if len(client.Requests()) != requests {
		t.Error("a cached package triggered another API request")
	}
}

func TestAPIPublishedVersionsCache_ListFailureIsReturnedAndNotCached(t *testing.T) {
	client := rmtesting.NewFakeHTTPClient()
	client.OnGetStatus("/api/registry/packages/pulumi/pulumi/aws/versions", http.StatusInternalServerError, nil)
	cache := NewAPIPublishedVersionsCache(NewAPIClientWithHTTPClient("https://api.example.com", "t", client))

	if _, err := cache.IsPublished(PackageSpec{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "1.0.0"}); err == nil {
		t.Fatal("expected an error")
	}
	if pkgs, _ := cache.CacheStats(); pkgs != 0 {
		t.Errorf("cached %d packages after a failure, want 0", pkgs)
	}
}
