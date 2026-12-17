package registrymirror

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writePublisherMapping(t *testing.T, content string) string {
	t.Helper()
	repo := t.TempDir()
	dir := filepath.Join(repo, "tools", "resourcedocsgen", "pkg", "publishers")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "publisher-names.json"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return repo
}

func TestLoadPublisherMapping(t *testing.T) {
	mapping, err := LoadPublisherMapping(writePublisherMapping(t, `{"Pulumi":"pulumi","Pulumiverse":"pulumiverse"}`))
	if err != nil {
		t.Fatalf("error = %v", err)
	}

	if got := mapping.Resolve("Pulumiverse"); got != "pulumiverse" {
		t.Errorf("Resolve(Pulumiverse) = %q", got)
	}
	if got := mapping.Resolve("Unknown"); got != "Unknown" {
		t.Errorf("Resolve(Unknown) = %q, want the name unchanged", got)
	}
}

func TestLoadPublisherMapping_Errors(t *testing.T) {
	_, err := LoadPublisherMapping(t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "failed to read publisher mapping") {
		t.Errorf("missing file: error = %v", err)
	}

	_, err = LoadPublisherMapping(writePublisherMapping(t, `[1,2]`))
	if err == nil || !strings.Contains(err.Error(), "failed to parse publisher mapping") {
		t.Errorf("bad JSON: error = %v", err)
	}
}

func TestPublisherMapping_NilResolvesToName(t *testing.T) {
	var mapping PublisherMapping
	if got := mapping.Resolve("Pulumi"); got != "Pulumi" {
		t.Errorf("Resolve() = %q", got)
	}
}
