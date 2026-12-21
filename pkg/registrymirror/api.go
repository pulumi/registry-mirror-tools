package registrymirror

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"time"
)

type APIClient struct {
	baseURL    string
	token      string
	httpClient HTTPClient
	logWriter  io.Writer
}

func (c *APIClient) logAPI(format string, args ...interface{}) {
	if c.logWriter == nil {
		return
	}
	_, _ = fmt.Fprintf(c.logWriter, ColorGray+"[api] "+format+ColorReset+"\n", args...)
}

func (c *APIClient) WithLogWriter(w io.Writer) *APIClient {
	return &APIClient{
		baseURL:    c.baseURL,
		token:      c.token,
		httpClient: c.httpClient,
		logWriter:  w,
	}
}

func NewAPIClient(baseURL, token string) *APIClient {
	return &APIClient{
		baseURL: baseURL,
		token:   token,
		httpClient: &http.Client{
			Timeout: 60 * time.Second,
		},
		logWriter: os.Stderr,
	}
}

func NewAPIClientWithHTTPClient(baseURL, token string, client HTTPClient) *APIClient {
	return &APIClient{
		baseURL:    baseURL,
		token:      token,
		httpClient: client,
	}
}

func (c *APIClient) packageURL(source, publisher, name string) string {
	return c.baseURL + "/api/registry/packages/" + neturl.PathEscape(source) + "/" + neturl.PathEscape(publisher) + "/" + neturl.PathEscape(name)
}

func (c *APIClient) CheckVersionExists(source, publisher, name, version string) (bool, error) {
	url := c.packageURL(source, publisher, name) + "/versions/" + neturl.PathEscape(version)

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
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusOK {
		return true, nil
	}
	if resp.StatusCode == http.StatusNotFound {
		return false, nil
	}

	return false, fmt.Errorf("unexpected status: %d", resp.StatusCode)
}

type StartPublishRequest struct {
	Version     string  `json:"version"`
	PublishedAt *string `json:"publishedAt,omitempty"`
}

type StartPublishResponse struct {
	OperationID string     `json:"operationId"`
	UploadURLs  UploadURLs `json:"uploadURLs"`
}

type UploadURLs struct {
	Schema                    string `json:"schema"`
	Index                     string `json:"index"`
	InstallationConfiguration string `json:"installationConfiguration"`
}

func (c *APIClient) StartPublish(source, publisher, name, version string, publishedAt *int64) (*StartPublishResponse, error) {
	url := c.packageURL(source, publisher, name) + "/versions"

	reqBody := StartPublishRequest{
		Version: version,
	}
	if publishedAt != nil && *publishedAt > 0 {
		ts := time.Unix(*publishedAt, 0).UTC().Format(time.RFC3339)
		reqBody.PublishedAt = &ts
	}
	body, _ := json.Marshal(reqBody)

	req, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "token "+c.token)

	c.logAPI("POST %s/%s/%s/versions (version=%s)", source, publisher, name, version)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.logAPI("-> error: %v", err)
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, _ := io.ReadAll(resp.Body)
	c.logAPI("-> %d", resp.StatusCode)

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

func (c *APIClient) UploadArtifact(presignedURL string, data []byte) error {
	return c.UploadArtifactNamed(presignedURL, data, "artifact")
}

func (c *APIClient) UploadArtifactNamed(presignedURL string, data []byte, name string) error {
	sizeKB := float64(len(data)) / 1024
	c.logAPI("PUT %s (%.1f kB)", name, sizeKB)

	req, err := http.NewRequest("PUT", presignedURL, bytes.NewReader(data))
	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/octet-stream")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		// A *url.Error carries the presigned URL, signature included, so report only its cause.
		var urlErr *neturl.Error
		if errors.As(err, &urlErr) {
			err = fmt.Errorf("upload %s: %w", name, urlErr.Err)
		}
		c.logAPI("-> error: %v", err)
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	c.logAPI("-> %d", resp.StatusCode)

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("upload failed: %d: %s", resp.StatusCode, string(body))
	}

	return nil
}

func (c *APIClient) CompletePublish(source, publisher, name, version, operationID string) error {
	url := c.packageURL(source, publisher, name) + "/versions/" + neturl.PathEscape(version) + "/complete"

	body, _ := json.Marshal(map[string]string{"operationId": operationID})

	req, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "token "+c.token)

	c.logAPI("POST %s/%s/%s/versions/%s/complete", source, publisher, name, version)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.logAPI("-> error: %v", err)
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	c.logAPI("-> %d", resp.StatusCode)

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("complete publish failed: %d: %s", resp.StatusCode, string(body))
	}

	return nil
}

var ErrAlreadyPublished = fmt.Errorf("version already published")

func (c *APIClient) ListPublishedVersions(source, publisher, name string) ([]string, error) {
	var versions []string
	var continuationToken string

	c.logAPI("GET %s/%s/%s/versions", source, publisher, name)

	for {
		url := c.packageURL(source, publisher, name) + "/versions"
		if continuationToken != "" {
			url += "?continuationToken=" + neturl.QueryEscape(continuationToken)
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
			c.logAPI("-> error: %v", err)
			return nil, err
		}

		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()

		c.logAPI("-> %d", resp.StatusCode)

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
