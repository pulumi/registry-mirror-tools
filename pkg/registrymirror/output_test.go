package registrymirror

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("closed pipe") }

func TestWriteSpecs(t *testing.T) {
	specs := []PackageSpec{
		{Source: "pulumi", Publisher: "pulumi", Name: "aws", Version: "6.0.0"},
		{Source: "pulumi", Publisher: "pulumi", Name: "gcp", Version: "7.0.0"},
	}

	t.Run("ndjson writes one object per line", func(t *testing.T) {
		for _, format := range []string{FormatNDJSON, ""} {
			var out bytes.Buffer
			if err := WriteSpecs(&out, specs, format); err != nil {
				t.Fatalf("format %q: error = %v", format, err)
			}
			lines := strings.Split(strings.TrimSpace(out.String()), "\n")
			if len(lines) != 2 || !strings.HasPrefix(lines[0], "{") || !strings.Contains(lines[1], `"name":"gcp"`) {
				t.Errorf("format %q: output = %q", format, out.String())
			}
		}
	})

	t.Run("json-array writes an indented array", func(t *testing.T) {
		var out bytes.Buffer
		if err := WriteSpecs(&out, specs, FormatJSONArray); err != nil {
			t.Fatalf("error = %v", err)
		}
		if !strings.HasPrefix(out.String(), "[\n  {") {
			t.Errorf("output = %q, want an indented array", out.String())
		}
	})

	t.Run("no specs writes nothing", func(t *testing.T) {
		for _, format := range []string{FormatNDJSON, FormatJSONArray} {
			var out bytes.Buffer
			if err := WriteSpecs(&out, nil, format); err != nil {
				t.Fatalf("format %q: error = %v", format, err)
			}
			if out.Len() != 0 {
				t.Errorf("format %q: output = %q, want empty", format, out.String())
			}
		}
	})

	t.Run("unknown format is rejected", func(t *testing.T) {
		err := WriteSpecs(&bytes.Buffer{}, specs, "yaml")
		if err == nil || !strings.Contains(err.Error(), "unknown format: yaml") {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("write errors are returned", func(t *testing.T) {
		if err := WriteSpecs(failingWriter{}, specs, FormatNDJSON); err == nil {
			t.Error("expected a write error for ndjson")
		}
		if err := WriteSpecs(failingWriter{}, specs, FormatJSONArray); err == nil {
			t.Error("expected a write error for json-array")
		}
	})
}

func TestSplitList(t *testing.T) {
	tests := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"aws", []string{"aws"}},
		{"aws, gcp ,random", []string{"aws", "gcp", "random"}},
	}

	for _, tt := range tests {
		got := SplitList(tt.in)
		if len(got) != len(tt.want) {
			t.Errorf("SplitList(%q) = %v, want %v", tt.in, got, tt.want)
			continue
		}
		for i := range got {
			if got[i] != tt.want[i] {
				t.Errorf("SplitList(%q) = %v, want %v", tt.in, got, tt.want)
			}
		}
	}
}
