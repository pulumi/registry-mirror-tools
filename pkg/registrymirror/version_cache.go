package registrymirror

import (
	"fmt"
)

// PublishedVersionsCache checks if package versions are already published.
type PublishedVersionsCache interface {
	IsPublished(spec PackageSpec) (bool, error)
}

// APIPublishedVersionsCache implements PublishedVersionsCache using the registry API.
// It lazily fetches and caches all versions for a package on first access.
type APIPublishedVersionsCache struct {
	api   *APIClient
	cache map[string]map[string]bool // "source/publisher/name" -> version -> true
}

// NewAPIPublishedVersionsCache creates a cache backed by the registry API.
func NewAPIPublishedVersionsCache(api *APIClient) *APIPublishedVersionsCache {
	return &APIPublishedVersionsCache{
		api:   api,
		cache: make(map[string]map[string]bool),
	}
}

func (c *APIPublishedVersionsCache) packageKey(spec PackageSpec) string {
	return fmt.Sprintf("%s/%s/%s", spec.Source, spec.Publisher, spec.Name)
}

// IsPublished checks if a version is already published.
// On first call for a package, fetches all versions and caches them.
func (c *APIPublishedVersionsCache) IsPublished(spec PackageSpec) (bool, error) {
	key := c.packageKey(spec)

	if _, ok := c.cache[key]; !ok {
		versions, err := c.api.ListPublishedVersions(spec.Source, spec.Publisher, spec.Name)
		if err != nil {
			return false, err
		}

		c.cache[key] = make(map[string]bool)
		for _, v := range versions {
			c.cache[key][v] = true
		}
	}

	return c.cache[key][spec.Version], nil
}

// noopPublishedVersionsCache always returns false (nothing is published).
type noopPublishedVersionsCache struct{}

func (noopPublishedVersionsCache) IsPublished(PackageSpec) (bool, error) {
	return false, nil
}
