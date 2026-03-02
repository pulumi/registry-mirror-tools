package registrymirror

import (
	"testing"
)

func TestParsePackageSpec(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    PackageSpec
		wantErr bool
	}{
		{
			name:  "short format",
			input: "pulumi/pulumi/aws@4.0.0",
			want: PackageSpec{
				Source:    "pulumi",
				Publisher: "pulumi",
				Name:      "aws",
				Version:   "4.0.0",
			},
		},
		{
			name:  "short format with v prefix",
			input: "pulumi/pulumi/aws@v4.0.0",
			want: PackageSpec{
				Source:    "pulumi",
				Publisher: "pulumi",
				Name:      "aws",
				Version:   "4.0.0",
			},
		},
		{
			name:  "registry URL format",
			input: "registry://packages/pulumi/pulumi/aws@4.0.0",
			want: PackageSpec{
				Source:    "pulumi",
				Publisher: "pulumi",
				Name:      "aws",
				Version:   "4.0.0",
			},
		},
		{
			name:  "with whitespace",
			input: "  pulumi/pulumi/aws@4.0.0  ",
			want: PackageSpec{
				Source:    "pulumi",
				Publisher: "pulumi",
				Name:      "aws",
				Version:   "4.0.0",
			},
		},
		{
			name:  "opentofu source",
			input: "opentofu/pulumiverse/random@3.5.0",
			want: PackageSpec{
				Source:    "opentofu",
				Publisher: "pulumiverse",
				Name:      "random",
				Version:   "3.5.0",
			},
		},
		{
			name:    "missing version",
			input:   "pulumi/pulumi/aws",
			wantErr: true,
		},
		{
			name:    "empty version",
			input:   "pulumi/pulumi/aws@",
			wantErr: true,
		},
		{
			name:    "too few path segments",
			input:   "pulumi/aws@4.0.0",
			wantErr: true,
		},
		{
			name:    "too many path segments",
			input:   "pulumi/pulumi/extra/aws@4.0.0",
			wantErr: true,
		},
		{
			name:    "empty source",
			input:   "/pulumi/aws@4.0.0",
			wantErr: true,
		},
		{
			name:    "invalid registry URL",
			input:   "registry://invalid/pulumi/pulumi/aws@4.0.0",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParsePackageSpec(tt.input)
			if (err != nil) != tt.wantErr {
				t.Errorf("ParsePackageSpec() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && got != tt.want {
				t.Errorf("ParsePackageSpec() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPackageSpecString(t *testing.T) {
	spec := PackageSpec{
		Source:    "pulumi",
		Publisher: "pulumi",
		Name:      "aws",
		Version:   "4.0.0",
	}

	got := spec.String()
	want := "pulumi/pulumi/aws@4.0.0"
	if got != want {
		t.Errorf("PackageSpec.String() = %q, want %q", got, want)
	}
}

func TestPackageSpecRegistryURL(t *testing.T) {
	spec := PackageSpec{
		Source:    "pulumi",
		Publisher: "pulumi",
		Name:      "aws",
		Version:   "4.0.0",
	}

	got := spec.RegistryURL()
	want := "registry://packages/pulumi/pulumi/aws@4.0.0"
	if got != want {
		t.Errorf("PackageSpec.RegistryURL() = %q, want %q", got, want)
	}
}

func TestPackageStatusFromVersion(t *testing.T) {
	tests := []struct {
		version string
		want    string
	}{
		{"0.1.0", "public_preview"},
		{"0.99.0", "public_preview"},
		{"v0.1.0", "public_preview"},
		{"1.0.0", "ga"},
		{"v1.0.0", "ga"},
		{"4.0.0", "ga"},
		{"10.2.3", "ga"},
	}

	for _, tt := range tests {
		t.Run(tt.version, func(t *testing.T) {
			got := PackageStatusFromVersion(tt.version)
			if got != tt.want {
				t.Errorf("PackageStatusFromVersion(%q) = %q, want %q", tt.version, got, tt.want)
			}
		})
	}
}
