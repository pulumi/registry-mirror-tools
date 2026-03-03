package registrymirror

import (
	"fmt"
	"sync"
)

type PublishedVersionsCache interface {
	IsPublished(spec PackageSpec) (bool, error)
}

// APIPublishedVersionsCache lazily fetches and caches all versions for a package on first access.
type APIPublishedVersionsCache struct {
	api   *APIClient
	mu    sync.RWMutex
	cache map[string]map[string]bool // "source/publisher/name" -> version -> true
}

func NewAPIPublishedVersionsCache(api *APIClient) *APIPublishedVersionsCache {
	return &APIPublishedVersionsCache{
		api:   api,
		cache: make(map[string]map[string]bool),
	}
}

func (c *APIPublishedVersionsCache) packageKey(spec PackageSpec) string {
	return fmt.Sprintf("%s/%s/%s", spec.Source, spec.Publisher, spec.Name)
}

func (c *APIPublishedVersionsCache) IsPublished(spec PackageSpec) (bool, error) {
	key := c.packageKey(spec)

	c.mu.RLock()
	versions, cached := c.cache[key]
	c.mu.RUnlock()

	if !cached {
		fetchedVersions, err := c.api.ListPublishedVersions(spec.Source, spec.Publisher, spec.Name)
		if err != nil {
			return false, err
		}

		versions = make(map[string]bool)
		for _, v := range fetchedVersions {
			versions[normalizeVersion(v)] = true
		}

		c.mu.Lock()
		c.cache[key] = versions
		c.mu.Unlock()
	}

	normalized := normalizeVersion(spec.Version)
	return versions[normalized], nil
}

func (c *APIPublishedVersionsCache) CacheStats() (packages int, versions int) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	packages = len(c.cache)
	for _, v := range c.cache {
		versions += len(v)
	}
	return
}

func (c *APIPublishedVersionsCache) VersionsForPackage(source, publisher, name string) []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	key := fmt.Sprintf("%s/%s/%s", source, publisher, name)
	var versions []string
	for v := range c.cache[key] {
		versions = append(versions, v)
	}
	return versions
}

type noopPublishedVersionsCache struct{}

func (noopPublishedVersionsCache) IsPublished(PackageSpec) (bool, error) {
	return false, nil
}
