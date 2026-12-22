package registrymirror

import "testing"

const testSourceCommit = "0123456789abcdef0123456789abcdef01234567"

func TestBuildURLsAtSourceCommit(t *testing.T) {
	tests := []struct {
		name        string
		pkg         *RegistryPackageYAML
		wantSchema  string
		wantDocs    string
		wantInstall string
	}{
		{
			name: "pins a schema built from schema_file_path",
			pkg: &RegistryPackageYAML{
				RepoURL:        "https://github.com/pulumi/pulumi-aws",
				SchemaFilePath: "schema.yaml",
				Version:        "6.0.0",
				SourceCommit:   testSourceCommit,
			},
			wantSchema:  "https://raw.githubusercontent.com/pulumi/pulumi-aws/" + testSourceCommit + "/schema.yaml",
			wantDocs:    "https://raw.githubusercontent.com/pulumi/pulumi-aws/" + testSourceCommit + "/docs/_index.md",
			wantInstall: "https://raw.githubusercontent.com/pulumi/pulumi-aws/" + testSourceCommit + "/docs/installation-configuration.md",
		},
		{
			name: "uses schema_file_url as is",
			pkg: &RegistryPackageYAML{
				RepoURL:       "https://github.com/pulumi/pulumi-aws",
				SchemaFileURL: "https://raw.githubusercontent.com/pulumi/pulumi-aws/v6.0.0/schema.json",
				Version:       "6.0.0",
				SourceCommit:  testSourceCommit,
			},
			wantSchema:  "https://raw.githubusercontent.com/pulumi/pulumi-aws/v6.0.0/schema.json",
			wantDocs:    "https://raw.githubusercontent.com/pulumi/pulumi-aws/" + testSourceCommit + "/docs/_index.md",
			wantInstall: "https://raw.githubusercontent.com/pulumi/pulumi-aws/" + testSourceCommit + "/docs/installation-configuration.md",
		},
		{
			name: "falls back to the tag without a source commit",
			pkg: &RegistryPackageYAML{
				RepoURL:       "https://github.com/pulumi/pulumi-aws",
				SchemaFileURL: "https://raw.githubusercontent.com/pulumi/pulumi-aws/v6.0.0/schema.json",
				Version:       "6.0.0",
			},
			wantSchema:  "https://raw.githubusercontent.com/pulumi/pulumi-aws/v6.0.0/schema.json",
			wantDocs:    "https://raw.githubusercontent.com/pulumi/pulumi-aws/v6.0.0/docs/_index.md",
			wantInstall: "https://raw.githubusercontent.com/pulumi/pulumi-aws/v6.0.0/docs/installation-configuration.md",
		},
		{
			name: "ignores a source commit that is not a full SHA",
			pkg: &RegistryPackageYAML{
				RepoURL:       "https://github.com/pulumi/pulumi-aws",
				SchemaFileURL: "https://raw.githubusercontent.com/pulumi/pulumi-aws/v6.0.0/schema.json",
				Version:       "6.0.0",
				SourceCommit:  "main",
			},
			wantSchema:  "https://raw.githubusercontent.com/pulumi/pulumi-aws/v6.0.0/schema.json",
			wantDocs:    "https://raw.githubusercontent.com/pulumi/pulumi-aws/v6.0.0/docs/_index.md",
			wantInstall: "https://raw.githubusercontent.com/pulumi/pulumi-aws/v6.0.0/docs/installation-configuration.md",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := BuildSchemaURL(tt.pkg); got != tt.wantSchema {
				t.Errorf("BuildSchemaURL() = %q, want %q", got, tt.wantSchema)
			}
			if got := BuildDocsURL(tt.pkg, "pulumi"); got != tt.wantDocs {
				t.Errorf("BuildDocsURL() = %q, want %q", got, tt.wantDocs)
			}
			if got := BuildInstallConfigURL(tt.pkg); got != tt.wantInstall {
				t.Errorf("BuildInstallConfigURL() = %q, want %q", got, tt.wantInstall)
			}
		})
	}
}

func TestBuildDocsURLOpenTofuIgnoresSourceCommit(t *testing.T) {
	pkg := &RegistryPackageYAML{Name: "hashicorp-random", Version: "4.0.0", SourceCommit: testSourceCommit}
	want := "https://djoiyj6oj2oxz.cloudfront.net/docs/registry.opentofu.org/hashicorp/random/4.0.0/index.md"
	if got := BuildDocsURL(pkg, "opentofu"); got != want {
		t.Errorf("BuildDocsURL() = %q, want %q", got, want)
	}
}
