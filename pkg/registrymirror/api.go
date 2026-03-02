package registrymirror

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

func logAPI(format string, args ...interface{}) {
	fmt.Fprintf(os.Stderr, ColorGray+"[api] "+format+ColorReset+"\n", args...)
}

// APIClient interacts with the Pulumi registry API.
type APIClient struct {
	baseURL    string
	token      string
	httpClient HTTPClient
}

// NewAPIClient creates a new API client.
func NewAPIClient(baseURL, token string) *APIClient {
	if baseURL == "" {
		baseURL = "https://api.pulumi.com"
	}
	return &APIClient{
		baseURL: baseURL,
		token:   token,
		httpClient: &http.Client{
			Timeout: 60 * time.Second,
		},
	}
}

// NewAPIClientWithHTTPClient creates an API client with a custom HTTP client.
func NewAPIClientWithHTTPClient(baseURL, token string, client HTTPClient) *APIClient {
	if baseURL == "" {
		baseURL = "https://api.pulumi.com"
	}
	return &APIClient{
		baseURL:    baseURL,
		token:      token,
		httpClient: client,
	}
}

// CheckVersionExists checks if a package version already exists.
func (c *APIClient) CheckVersionExists(source, publisher, name, version string) (bool, error) {
	url := fmt.Sprintf("%s/api/registry/packages/%s/%s/%s/versions/%s",
		c.baseURL, source, publisher, name, version)

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return false, err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "token "+c.token)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		return true, nil
	}
	if resp.StatusCode == http.StatusNotFound {
		return false, nil
	}

	return false, fmt.Errorf("unexpected status: %d", resp.StatusCode)
}

// StartPublishRequest is the request body for starting a publish operation.
type StartPublishRequest struct {
	Version     string `json:"version"`
	PublishedAt *int64 `json:"publishedAt,omitempty"`
}

// StartPublishResponse contains the response from starting a publish operation.
type StartPublishResponse struct {
	OperationID string     `json:"operationId"`
	UploadURLs  UploadURLs `json:"uploadURLs"`
}

// UploadURLs contains presigned URLs for uploading artifacts.
type UploadURLs struct {
	Schema                    string `json:"schema"`
	Index                     string `json:"index"`
	InstallationConfiguration string `json:"installationConfiguration"`
}

// StartPublish initiates a publish operation.
func (c *APIClient) StartPublish(source, publisher, name, version string, publishedAt *int64) (*StartPublishResponse, error) {
	url := fmt.Sprintf("%s/api/registry/packages/%s/%s/%s/versions",
		c.baseURL, source, publisher, name)

	reqBody := StartPublishRequest{
		Version:     version,
		PublishedAt: publishedAt,
	}
	body, _ := json.Marshal(reqBody)

	req, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "token "+c.token)

	logAPI("POST %s/%s/%s/versions (version=%s)", source, publisher, name, version)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		logAPI("-> error: %v", err)
		return nil, err
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	logAPI("-> %d", resp.StatusCode)

	if resp.StatusCode == http.StatusConflict {
		return nil, ErrAlreadyPublished
	}

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusAccepted {
		return nil, fmt.Errorf("start publish failed: %d: %s", resp.StatusCode, string(respBody))
	}

	var result StartPublishResponse
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, err
	}

	return &result, nil
}

// UploadArtifact uploads an artifact to a presigned URL.
func (c *APIClient) UploadArtifact(presignedURL string, data []byte) error {
	return c.UploadArtifactNamed(presignedURL, data, "artifact")
}

// UploadArtifactNamed uploads an artifact with a name for logging.
func (c *APIClient) UploadArtifactNamed(presignedURL string, data []byte, name string) error {
	sizeKB := float64(len(data)) / 1024
	logAPI("PUT %s (%.1f kB)", name, sizeKB)

	req, err := http.NewRequest("PUT", presignedURL, bytes.NewReader(data))
	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/octet-stream")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		logAPI("-> error: %v", err)
		return err
	}
	defer resp.Body.Close()

	logAPI("-> %d", resp.StatusCode)

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("upload failed: %d: %s", resp.StatusCode, string(body))
	}

	return nil
}

// CompletePublish finalizes a publish operation.
func (c *APIClient) CompletePublish(source, publisher, name, version, operationID string) error {
	url := fmt.Sprintf("%s/api/registry/packages/%s/%s/%s/versions/%s/complete",
		c.baseURL, source, publisher, name, version)

	body, _ := json.Marshal(map[string]string{"operationId": operationID})

	req, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "token "+c.token)

	logAPI("POST %s/%s/%s/versions/%s/complete", source, publisher, name, version)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		logAPI("-> error: %v", err)
		return err
	}
	defer resp.Body.Close()

	logAPI("-> %d", resp.StatusCode)

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("complete publish failed: %d: %s", resp.StatusCode, string(body))
	}

	return nil
}

// ErrAlreadyPublished indicates the version is already published.
var ErrAlreadyPublished = fmt.Errorf("version already published")

// ListPublishedVersions fetches all published versions for a package, handling pagination.
func (c *APIClient) ListPublishedVersions(source, publisher, name string) ([]string, error) {
	var versions []string
	var continuationToken string

	logAPI("GET %s/%s/%s/versions", source, publisher, name)

	for {
		url := fmt.Sprintf("%s/api/registry/packages/%s/%s/%s/versions",
			c.baseURL, source, publisher, name)
		if continuationToken != "" {
			url += "?continuationToken=" + continuationToken
		}

		req, err := http.NewRequest("GET", url, nil)
		if err != nil {
			return nil, err
		}
		if c.token != "" {
			req.Header.Set("Authorization", "token "+c.token)
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			logAPI("-> error: %v", err)
			return nil, err
		}

		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		logAPI("-> %d", resp.StatusCode)

		if resp.StatusCode == http.StatusNotFound {
			return versions, nil
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("list versions failed: %d: %s", resp.StatusCode, string(body))
		}

		var result struct {
			Packages []struct {
				Version string `json:"version"`
			} `json:"packages"`
			ContinuationToken *string `json:"continuationToken"`
		}
		if err := json.Unmarshal(body, &result); err != nil {
			return nil, err
		}

		for _, pkg := range result.Packages {
			versions = append(versions, pkg.Version)
		}

		if result.ContinuationToken == nil || *result.ContinuationToken == "" {
			break
		}
		continuationToken = *result.ContinuationToken
	}

	return versions, nil
}
