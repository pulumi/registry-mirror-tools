package registrymirror

import (
	"testing"

	"github.com/Masterminds/semver/v3"
)

func TestParseVersions(t *testing.T) {
	tests := []struct {
		name     string
		versions []string
		want     []string
	}{
		{
			name:     "valid versions",
			versions: []string{"1.0.0", "2.0.0", "3.0.0"},
			want:     []string{"1.0.0", "2.0.0", "3.0.0"},
		},
		{
			name:     "with v prefix",
			versions: []string{"v1.0.0", "v2.0.0"},
			want:     []string{"1.0.0", "2.0.0"},
		},
		{
			name:     "skips invalid versions",
			versions: []string{"1.0.0", "invalid", "2.0.0", "also-bad"},
			want:     []string{"1.0.0", "2.0.0"},
		},
		{
			name:     "empty input",
			versions: []string{},
			want:     nil,
		},
		{
			name:     "all invalid",
			versions: []string{"bad", "worse", "terrible"},
			want:     nil,
		},
		{
			name:     "prerelease versions",
			versions: []string{"1.0.0-alpha", "1.0.0-beta.1", "1.0.0"},
			want:     []string{"1.0.0-alpha", "1.0.0-beta.1", "1.0.0"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseVersions(tt.versions)
			if len(got) != len(tt.want) {
				t.Errorf("ParseVersions() returned %d versions, want %d", len(got), len(tt.want))
				return
			}
			for i, v := range got {
				if v.String() != tt.want[i] {
					t.Errorf("ParseVersions()[%d] = %s, want %s", i, v.String(), tt.want[i])
				}
			}
		})
	}
}

func TestSortVersions(t *testing.T) {
	versions := ParseVersions([]string{"1.0.0", "3.0.0", "2.0.0", "2.1.0", "1.5.0"})
	SortVersions(versions)

	want := []string{"3.0.0", "2.1.0", "2.0.0", "1.5.0", "1.0.0"}
	for i, v := range versions {
		if v.String() != want[i] {
			t.Errorf("SortVersions()[%d] = %s, want %s", i, v.String(), want[i])
		}
	}
}

func TestSortVersionsEmpty(t *testing.T) {
	var versions []*semver.Version
	SortVersions(versions)
	if len(versions) != 0 {
		t.Errorf("SortVersions(nil) should return empty slice")
	}
}

func TestFilterByRange(t *testing.T) {
	tests := []struct {
		name       string
		versions   []string
		constraint string
		want       []string
		wantErr    bool
	}{
		{
			name:       "greater than or equal",
			versions:   []string{"1.0.0", "2.0.0", "3.0.0", "4.0.0"},
			constraint: ">=3.0.0",
			want:       []string{"3.0.0", "4.0.0"},
		},
		{
			name:       "caret constraint",
			versions:   []string{"2.0.0", "2.1.0", "2.2.0", "3.0.0"},
			constraint: "^2.0.0",
			want:       []string{"2.0.0", "2.1.0", "2.2.0"},
		},
		{
			name:       "tilde constraint",
			versions:   []string{"2.0.0", "2.0.1", "2.1.0", "3.0.0"},
			constraint: "~2.0.0",
			want:       []string{"2.0.0", "2.0.1"},
		},
		{
			name:       "exact version",
			versions:   []string{"1.0.0", "2.0.0", "3.0.0"},
			constraint: "2.0.0",
			want:       []string{"2.0.0"},
		},
		{
			name:       "range",
			versions:   []string{"1.0.0", "2.0.0", "3.0.0", "4.0.0"},
			constraint: ">=2.0.0 <4.0.0",
			want:       []string{"2.0.0", "3.0.0"},
		},
		{
			name:       "no matches",
			versions:   []string{"1.0.0", "2.0.0"},
			constraint: ">=5.0.0",
			want:       nil,
		},
		{
			name:       "invalid constraint",
			versions:   []string{"1.0.0"},
			constraint: "not-a-version",
			wantErr:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			versions := ParseVersions(tt.versions)
			got, err := FilterByRange(versions, tt.constraint)
			if (err != nil) != tt.wantErr {
				t.Errorf("FilterByRange() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if tt.wantErr {
				return
			}
			if len(got) != len(tt.want) {
				t.Errorf("FilterByRange() returned %d versions, want %d", len(got), len(tt.want))
				return
			}
			for i, v := range got {
				if v.String() != tt.want[i] {
					t.Errorf("FilterByRange()[%d] = %s, want %s", i, v.String(), tt.want[i])
				}
			}
		})
	}
}

func TestFilterVersions(t *testing.T) {
	tests := []struct {
		name       string
		versions   []string
		majorCount int
		minorCount int
		want       []string
	}{
		{
			name:       "one minor per major",
			versions:   []string{"1.0.0", "1.5.0", "2.0.0", "2.3.0", "3.0.0", "3.1.0"},
			majorCount: 0,
			minorCount: 1,
			want:       []string{"3.1.0", "2.3.0", "1.5.0"},
		},
		{
			name:       "two minors per major",
			versions:   []string{"3.2.0", "3.1.0", "3.0.0", "2.5.0", "2.4.0", "2.3.0", "1.1.0", "1.0.0"},
			majorCount: 0,
			minorCount: 2,
			want:       []string{"3.2.0", "3.1.0", "2.5.0", "2.4.0", "1.1.0", "1.0.0"},
		},
		{
			name:       "two minors with patches",
			versions:   []string{"3.2.5", "3.2.4", "3.1.2", "3.1.0", "3.0.0"},
			majorCount: 0,
			minorCount: 2,
			want:       []string{"3.2.5", "3.1.2"},
		},
		{
			name:       "limit majors with minor count",
			versions:   []string{"1.0.0", "2.0.0", "3.0.0", "4.0.0"},
			majorCount: 2,
			minorCount: 1,
			want:       []string{"4.0.0", "3.0.0"},
		},
		{
			name:       "limit majors with multiple minors",
			versions:   []string{"4.1.0", "4.0.0", "3.1.0", "3.0.0", "2.1.0", "2.0.0"},
			majorCount: 2,
			minorCount: 2,
			want:       []string{"4.1.0", "4.0.0", "3.1.0", "3.0.0"},
		},
		{
			name:       "major only all versions from recent majors",
			versions:   []string{"4.2.0", "4.1.0", "4.0.0", "3.1.0", "3.0.0", "2.0.0", "1.0.0"},
			majorCount: 2,
			minorCount: 0,
			want:       []string{"4.2.0", "4.1.0", "4.0.0", "3.1.0", "3.0.0"},
		},
		{
			name:       "major only with patches",
			versions:   []string{"3.1.2", "3.1.1", "3.0.0", "2.5.0", "2.4.0", "1.0.0"},
			majorCount: 1,
			minorCount: 0,
			want:       []string{"3.1.2", "3.1.1", "3.0.0"},
		},
		{
			name:       "limit exceeds available",
			versions:   []string{"1.0.0", "2.0.0"},
			majorCount: 5,
			minorCount: 1,
			want:       []string{"2.0.0", "1.0.0"},
		},
		{
			name:       "single version",
			versions:   []string{"1.0.0"},
			majorCount: 0,
			minorCount: 1,
			want:       []string{"1.0.0"},
		},
		{
			name:       "empty input",
			versions:   []string{},
			majorCount: 0,
			minorCount: 1,
			want:       nil,
		},
		{
			name:       "unsorted input",
			versions:   []string{"2.0.0", "1.5.0", "3.1.0", "1.0.0", "2.5.0", "3.0.0"},
			majorCount: 0,
			minorCount: 1,
			want:       []string{"3.1.0", "2.5.0", "1.5.0"},
		},
		{
			name:       "minor count exceeds available",
			versions:   []string{"3.1.0", "3.0.0", "2.0.0"},
			majorCount: 0,
			minorCount: 5,
			want:       []string{"3.1.0", "3.0.0", "2.0.0"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			versions := ParseVersions(tt.versions)
			got := FilterVersions(versions, tt.majorCount, tt.minorCount)
			if len(got) != len(tt.want) {
				t.Errorf("FilterVersions() returned %d versions, want %d", len(got), len(tt.want))
				return
			}
			for i, v := range got {
				if v.String() != tt.want[i] {
					t.Errorf("FilterVersions()[%d] = %s, want %s", i, v.String(), tt.want[i])
				}
			}
		})
	}
}

func TestVersionString(t *testing.T) {
	v, _ := semver.NewVersion("v1.2.3")
	got := VersionString(v)
	if got != "v1.2.3" {
		t.Errorf("VersionString() = %q, want %q", got, "v1.2.3")
	}
}
