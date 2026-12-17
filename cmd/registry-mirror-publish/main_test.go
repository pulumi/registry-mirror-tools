package main

import (
	"bufio"
	"bytes"
	"strings"
	"testing"

	"github.com/pulumi/registry-mirror-tools/pkg/registrymirror"
)

func TestConfirmWithReader(t *testing.T) {
	specs := []registrymirror.PackageSpec{
		{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "6.0.0"},
		{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "5.0.0"},
		{Source: "pulumi", Publisher: "pulumi", Name: "gcp", Version: "7.0.0"},
	}

	tests := []struct {
		name     string
		input    string
		wantLen  int
		wantNil  bool
		wantVers []string
	}{
		{
			name:     "approve all with y",
			input:    "y\ny\ny\n",
			wantLen:  3,
			wantVers: []string{"6.0.0", "5.0.0", "7.0.0"},
		},
		{
			name:     "approve all with enter (default)",
			input:    "\n\n\n",
			wantLen:  3,
			wantVers: []string{"6.0.0", "5.0.0", "7.0.0"},
		},
		{
			name:     "approve package with p",
			input:    "p\ny\n",
			wantLen:  3,
			wantVers: []string{"6.0.0", "5.0.0", "7.0.0"},
		},
		{
			name:     "approve all remaining with a",
			input:    "a\n",
			wantLen:  3,
			wantVers: []string{"6.0.0", "5.0.0", "7.0.0"},
		},
		{
			name:    "quit with n",
			input:   "y\nn\n",
			wantNil: true,
		},
		{
			name:    "quit with q",
			input:   "q\n",
			wantNil: true,
		},
		{
			name:     "retry on unknown option",
			input:    "x\ny\ny\ny\n",
			wantLen:  3,
			wantVers: []string{"6.0.0", "5.0.0", "7.0.0"},
		},
		{
			name:     "skip with s",
			input:    "s\ny\ny\n",
			wantLen:  2,
			wantVers: []string{"5.0.0", "7.0.0"},
		},
		{
			name:    "mixed responses",
			input:   "y\nn\n",
			wantNil: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := bufio.NewReader(strings.NewReader(tt.input))
			var output bytes.Buffer

			approved, err := confirmWithReader(specs, reader, &output, registrymirror.NewPlainColorWriter())
			if err != nil {
				t.Fatalf("confirmWithReader() error = %v", err)
			}

			if tt.wantNil {
				if approved != nil {
					t.Errorf("confirmWithReader() = %v, want nil", approved)
				}
				return
			}

			if len(approved) != tt.wantLen {
				t.Errorf("confirmWithReader() returned %d specs, want %d", len(approved), tt.wantLen)
			}

			if tt.wantVers != nil {
				for i, want := range tt.wantVers {
					if i >= len(approved) {
						break
					}
					if approved[i].Version != want {
						t.Errorf("approved[%d].Version = %q, want %q", i, approved[i].Version, want)
					}
				}
			}
		})
	}
}

func TestConfirmWithReaderPackageApproval(t *testing.T) {
	specs := []registrymirror.PackageSpec{
		{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "6.0.0"},
		{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "5.0.0"},
		{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "4.0.0"},
		{Source: "pulumi", Publisher: "pulumi", Name: "gcp", Version: "7.0.0"},
		{Source: "pulumi", Publisher: "pulumi", Name: "gcp", Version: "6.0.0"},
	}

	reader := bufio.NewReader(strings.NewReader("p\np\n"))
	var output bytes.Buffer

	approved, err := confirmWithReader(specs, reader, &output, registrymirror.NewPlainColorWriter())
	if err != nil {
		t.Fatalf("confirmWithReader() error = %v", err)
	}

	if len(approved) != 5 {
		t.Errorf("confirmWithReader() returned %d specs, want 5", len(approved))
	}

	if !strings.Contains(output.String(), "+2 more versions") {
		t.Error("expected message about approving remaining aws versions")
	}
	if !strings.Contains(output.String(), "+1 more versions") {
		t.Error("expected message about approving remaining gcp versions")
	}
}

func TestConfirmWithReaderApproveAll(t *testing.T) {
	specs := []registrymirror.PackageSpec{
		{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "6.0.0"},
		{Source: "pulumi", Publisher: "pulumi", Name: "gcp", Version: "7.0.0"},
		{Source: "pulumi", Publisher: "pulumi", Name: "random", Version: "4.0.0"},
	}

	reader := bufio.NewReader(strings.NewReader("y\na\n"))
	var output bytes.Buffer

	approved, err := confirmWithReader(specs, reader, &output, registrymirror.NewPlainColorWriter())
	if err != nil {
		t.Fatalf("confirmWithReader() error = %v", err)
	}

	if len(approved) != 3 {
		t.Errorf("confirmWithReader() returned %d specs, want 3", len(approved))
	}

	if !strings.Contains(output.String(), "+1 remaining") {
		t.Error("expected message about approving all remaining versions")
	}
}

func TestCountRemaining(t *testing.T) {
	specs := []registrymirror.PackageSpec{
		{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "5.0.0"},
		{Source: "pulumi", Publisher: "pulumi", Name: "gcp", Version: "7.0.0"},
		{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "4.0.0"},
	}

	count := countRemaining(specs, "pulumi/pulumi/aws")
	if count != 2 {
		t.Errorf("countRemaining() = %d, want 2", count)
	}

	count = countRemaining(specs, "pulumi/pulumi/gcp")
	if count != 1 {
		t.Errorf("countRemaining() = %d, want 1", count)
	}

	count = countRemaining(specs, "pulumi/pulumi/nonexistent")
	if count != 0 {
		t.Errorf("countRemaining() = %d, want 0", count)
	}
}
