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

// FilterVersions filters versions by major and minor count.
// Versions are sorted descending (newest first) before processing.
// majorCount=0 means all majors, majorCount=N limits to N most recent majors.
// minorCount=0 means all versions (including patches), minorCount=N keeps N minors per major (latest patch only).
func FilterVersions(versions []*semver.Version, majorCount, minorCount int) []*semver.Version {
	SortVersions(versions)

	type majorMinor struct {
		major uint64
		minor uint64
	}

	seenMajors := make(map[uint64]int)
	seenMinors := make(map[majorMinor]bool)
	var majorsInOrder []uint64
	var result []*semver.Version

	for _, v := range versions {
		major := v.Major()
		minor := v.Minor()
		mm := majorMinor{major, minor}

		if majorCount > 0 && len(majorsInOrder) >= majorCount && seenMajors[major] == 0 {
			continue
		}

		if minorCount > 0 {
			if seenMajors[major] >= minorCount {
				continue
			}
			if seenMinors[mm] {
				continue
			}
		}

		if seenMajors[major] == 0 {
			majorsInOrder = append(majorsInOrder, major)
		}
		if !seenMinors[mm] {
			seenMajors[major]++
			seenMinors[mm] = true
		}
		result = append(result, v)
	}

	return result
}

// VersionString returns the string representation of a semver.Version.
func VersionString(v *semver.Version) string {
	return v.Original()
}
