package registrymirror

import (
	"sort"

	"github.com/Masterminds/semver/v3"
)

// ParseVersions parses version strings into semver.Version objects.
// Invalid versions are silently skipped.
func ParseVersions(versions []string) []*semver.Version {
	var parsed []*semver.Version
	for _, v := range versions {
		sv, err := semver.NewVersion(normalizeVersion(v))
		if err != nil {
			continue
		}
		parsed = append(parsed, sv)
	}
	return parsed
}

// SortVersions sorts versions in descending order (newest first).
func SortVersions(versions []*semver.Version) {
	sort.Slice(versions, func(i, j int) bool {
		return versions[i].GreaterThan(versions[j])
	})
}

// FilterByRange filters versions matching a semver constraint.
// Constraint can be any npm-style range like ">=4.0.0", "^5.0.0", "6.x", etc.
func FilterByRange(versions []*semver.Version, constraint string) ([]*semver.Version, error) {
	c, err := semver.NewConstraint(constraint)
	if err != nil {
		return nil, err
	}

	var filtered []*semver.Version
	for _, v := range versions {
		if c.Check(v) {
			filtered = append(filtered, v)
		}
	}
	return filtered, nil
}

// LatestPerMajor returns the latest version for each major version.
// Versions should be sorted descending before calling.
// If majorCount > 0, limits to the N most recent major versions.
func LatestPerMajor(versions []*semver.Version, majorCount int) []*semver.Version {
	SortVersions(versions)

	seen := make(map[uint64]bool)
	var majorsInOrder []uint64
	var result []*semver.Version

	for _, v := range versions {
		major := v.Major()
		if !seen[major] {
			seen[major] = true
			majorsInOrder = append(majorsInOrder, major)
			result = append(result, v)
		}
	}

	if majorCount > 0 && len(result) > majorCount {
		result = result[:majorCount]
	}

	return result
}

// VersionString returns the string representation of a semver.Version.
func VersionString(v *semver.Version) string {
	return v.Original()
}
