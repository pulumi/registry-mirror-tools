package registrymirror

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	rmtesting "github.com/pulumi/registry-mirror-tools/pkg/registrymirror/testing"
)

func apiWith(client HTTPClient) *APIClient {
	return NewAPIClientWithHTTPClient("https://api.example.com", "token", client)
}

func apiWithBaseURL(baseURL string) *APIClient {
	return NewAPIClientWithHTTPClient(baseURL, "token", rmtesting.NewFakeHTTPClient())
}

func TestAPIClient_TransportErrors(t *testing.T) {
	api := apiWith(failingHTTPClient{err: errors.New("connection reset")})

	calls := map[string]func() error{
		"CheckVersionExists": func() error { _, err := api.CheckVersionExists("s", "p", "n", "1.0.0"); return err },
		"StartPublish":       func() error { _, err := api.StartPublish("s", "p", "n", "1.0.0", nil); return err },
		"UploadArtifact":     func() error { return api.UploadArtifact("https://upload.example.com/x", []byte("x")) },
		"CompletePublish":    func() error { return api.CompletePublish("s", "p", "n", "1.0.0", "op") },
		"ListPublished":      func() error { _, err := api.ListPublishedVersions("s", "p", "n"); return err },
	}

	for name, call := range calls {
		if err := call(); err == nil || !strings.Contains(err.Error(), "connection reset") {
			t.Errorf("%s: error = %v, want the transport error", name, err)
		}
	}
}

func TestAPIClient_InvalidBaseURL(t *testing.T) {
	api := apiWithBaseURL("://bad")

	calls := map[string]func() error{
		"CheckVersionExists": func() error { _, err := api.CheckVersionExists("s", "p", "n", "1.0.0"); return err },
		"StartPublish":       func() error { _, err := api.StartPublish("s", "p", "n", "1.0.0", nil); return err },
		"CompletePublish":    func() error { return api.CompletePublish("s", "p", "n", "1.0.0", "op") },
		"ListPublished":      func() error { _, err := api.ListPublishedVersions("s", "p", "n"); return err },
	}

	for name, call := range calls {
		if err := call(); err == nil {
			t.Errorf("%s: expected an error for an unparsable URL", name)
		}
	}

	if err := apiWithBaseURL("https://x").UploadArtifact("://bad", nil); err == nil {
		t.Error("UploadArtifact: expected an error for an unparsable URL")
	}
}

func TestAPIClient_CheckVersionExists(t *testing.T) {
	tests := []struct {
		status  int
		want    bool
		wantErr bool
	}{
		{http.StatusOK, true, false},
		{http.StatusNotFound, false, false},
		{http.StatusInternalServerError, false, true},
	}

	for _, tt := range tests {
		client := rmtesting.NewFakeHTTPClient()
		client.OnGetStatus("/api/registry/packages/s/p/n/versions/1.0.0", tt.status, nil)

		got, err := apiWith(client).CheckVersionExists("s", "p", "n", "1.0.0")
		if got != tt.want || (err != nil) != tt.wantErr {
			t.Errorf("status %d: got %v, %v", tt.status, got, err)
		}
	}
}

func TestAPIClient_CheckVersionExistsWithoutTokenSendsNoAuthorization(t *testing.T) {
	client := rmtesting.NewFakeHTTPClient()
	client.OnGetStatus("/api/registry/packages/s/p/n/versions/1.0.0", http.StatusOK, nil)

	api := NewAPIClientWithHTTPClient("https://api.example.com", "", client)
	if _, err := api.CheckVersionExists("s", "p", "n", "1.0.0"); err != nil {
		t.Fatal(err)
	}

	if got := client.Requests()[0].Header.Get("Authorization"); got != "" {
		t.Errorf("Authorization = %q, want none", got)
	}
}

func TestAPIClient_StartPublish_Responses(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		{"conflict maps to already published", http.StatusConflict, "", ErrAlreadyPublished.Error()},
		{"server error includes the body", http.StatusInternalServerError, "kaput", "start publish failed: 500: kaput"},
		{"invalid JSON", http.StatusOK, "{nope", "invalid character"},
		{"created is accepted", http.StatusCreated, rmtesting.StartPublishResponseJSON("op-1"), ""},
		{"accepted is accepted", http.StatusAccepted, rmtesting.StartPublishResponseJSON("op-1"), ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := rmtesting.NewFakeHTTPClient()
			client.OnPost("/api/registry/packages/s/p/n/versions", tt.status, []byte(tt.body))

			resp, err := apiWith(client).StartPublish("s", "p", "n", "1.0.0", nil)
			if tt.wantErr == "" {
				if err != nil || resp.OperationID != "op-1" {
					t.Fatalf("got %v, %v", resp, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestAPIClient_StartPublish_ConflictIsDetectable(t *testing.T) {
	client := rmtesting.NewFakeHTTPClient()
	client.OnPost("/api/registry/packages/s/p/n/versions", http.StatusConflict, nil)

	_, err := apiWith(client).StartPublish("s", "p", "n", "1.0.0", nil)
	if !errors.Is(err, ErrAlreadyPublished) {
		t.Errorf("error = %v, want ErrAlreadyPublished", err)
	}
}

func TestAPIClient_StartPublish_IgnoresNonPositivePublishedAt(t *testing.T) {
	client := rmtesting.NewFakeHTTPClient()
	client.OnPost("/api/registry/packages/s/p/n/versions", http.StatusOK, []byte(rmtesting.StartPublishResponseJSON("op")))

	zero := int64(0)
	if _, err := apiWith(client).StartPublish("s", "p", "n", "1.0.0", &zero); err != nil {
		t.Fatal(err)
	}

	body := make([]byte, 200)
	n, _ := client.Requests()[0].Body.Read(body)
	if strings.Contains(string(body[:n]), "publishedAt") {
		t.Errorf("body = %s, want no publishedAt for a zero timestamp", body[:n])
	}
}

func TestAPIClient_UploadArtifactNamed_FailureIncludesBody(t *testing.T) {
	client := rmtesting.NewFakeHTTPClient()
	client.OnPut("/upload/x", http.StatusForbidden, []byte("expired"))

	err := apiWith(client).UploadArtifactNamed("https://upload.example.com/upload/x", []byte("data"), "schema")
	if err == nil || !strings.Contains(err.Error(), "upload failed: 403: expired") {
		t.Errorf("error = %v", err)
	}
}

func TestAPIClient_CompletePublish_Statuses(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusCreated, http.StatusNoContent} {
		client := rmtesting.NewFakeHTTPClient()
		client.OnPost("/api/registry/packages/s/p/n/versions/1.0.0/complete", status, nil)
		if err := apiWith(client).CompletePublish("s", "p", "n", "1.0.0", "op"); err != nil {
			t.Errorf("status %d: error = %v", status, err)
		}
	}

	client := rmtesting.NewFakeHTTPClient()
	client.OnPost("/api/registry/packages/s/p/n/versions/1.0.0/complete", http.StatusBadRequest, []byte("bad op"))
	err := apiWith(client).CompletePublish("s", "p", "n", "1.0.0", "op")
	if err == nil || !strings.Contains(err.Error(), "complete publish failed: 400: bad op") {
		t.Errorf("error = %v", err)
	}
}

func TestAPIClient_ListPublishedVersions(t *testing.T) {
	t.Run("follows continuation tokens", func(t *testing.T) {
		client := rmtesting.NewFakeHTTPClient()
		client.OnFunc("GET", "/api/registry/packages/s/p/n/versions", func(req *http.Request) *http.Response {
			if req.URL.Query().Get("continuationToken") == "next" {
				return response(http.StatusOK, `{"packages":[{"version":"2.0.0"}]}`, nil)
			}
			return response(http.StatusOK, `{"packages":[{"version":"1.0.0"}],"continuationToken":"next"}`, nil)
		})

		versions, err := apiWith(client).ListPublishedVersions("s", "p", "n")
		if err != nil || len(versions) != 2 || versions[0] != "1.0.0" || versions[1] != "2.0.0" {
			t.Errorf("versions = %v, err = %v", versions, err)
		}
	})

	t.Run("unknown package has no versions", func(t *testing.T) {
		client := rmtesting.NewFakeHTTPClient()
		client.OnGetStatus("/api/registry/packages/s/p/n/versions", http.StatusNotFound, nil)

		versions, err := apiWith(client).ListPublishedVersions("s", "p", "n")
		if err != nil || len(versions) != 0 {
			t.Errorf("versions = %v, err = %v", versions, err)
		}
	})

	t.Run("server error", func(t *testing.T) {
		client := rmtesting.NewFakeHTTPClient()
		client.OnGetStatus("/api/registry/packages/s/p/n/versions", http.StatusBadGateway, []byte("upstream"))

		_, err := apiWith(client).ListPublishedVersions("s", "p", "n")
		if err == nil || !strings.Contains(err.Error(), "list versions failed: 502: upstream") {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("invalid JSON", func(t *testing.T) {
		client := rmtesting.NewFakeHTTPClient()
		client.OnGet("/api/registry/packages/s/p/n/versions", []byte("{nope"))

		if _, err := apiWith(client).ListPublishedVersions("s", "p", "n"); err == nil {
			t.Error("expected a JSON error")
		}
	})
}

func TestAPIClient_WithLogWriterKeepsConnectionSettings(t *testing.T) {
	var logs strings.Builder
	client := rmtesting.NewFakeHTTPClient()
	client.OnGetStatus("/api/registry/packages/s/p/n/versions", http.StatusNotFound, nil)

	api := apiWith(client).WithLogWriter(&logs)
	if _, err := api.ListPublishedVersions("s", "p", "n"); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(logs.String(), "[api] GET s/p/n/versions") {
		t.Errorf("logs = %q, want the request logged to the custom writer", logs.String())
	}
	if got := client.Requests()[0].Header.Get("Authorization"); got != "token token" {
		t.Errorf("Authorization = %q, want the token kept", got)
	}
}

type erroringHTTPClient struct{ requests []*http.Request }

func (c *erroringHTTPClient) Do(req *http.Request) (*http.Response, error) {
	c.requests = append(c.requests, req)
	return nil, &url.Error{Op: "Put", URL: req.URL.String(), Err: errors.New("connection reset")}
}

func TestAPIClient_UploadErrorDoesNotIncludeThePresignedURL(t *testing.T) {
	client := NewAPIClientWithHTTPClient("https://api.example.com", "token", &erroringHTTPClient{})
	var log strings.Builder
	client = client.WithLogWriter(&log)

	err := client.UploadArtifactNamed("https://storage.example.com/upload/schema?X-Amz-Signature=secret", []byte("{}"), "schema")

	if err == nil || !strings.Contains(err.Error(), "connection reset") {
		t.Fatalf("error = %v, want the transport cause", err)
	}
	if strings.Contains(err.Error(), "secret") || strings.Contains(log.String(), "secret") {
		t.Errorf("presigned signature leaked: error %q, log %q", err, log.String())
	}
}

func TestAPIClient_EscapesPathSegments(t *testing.T) {
	httpClient := &erroringHTTPClient{}
	client := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)

	_, _ = client.CheckVersionExists("pulumi", "pulumi", "../../orgs/x?y=1#", "1.0.0")

	if got := httpClient.requests[0].URL.EscapedPath(); got != "/api/registry/packages/pulumi/pulumi/..%2F..%2Forgs%2Fx%3Fy=1%23/versions/1.0.0" {
		t.Errorf("path = %q", got)
	}
	if httpClient.requests[0].URL.RawQuery != "" {
		t.Errorf("query = %q, want none", httpClient.requests[0].URL.RawQuery)
	}
}

func TestAPIClient_EscapesTheContinuationToken(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	httpClient.OnFunc("GET", "/api/registry/packages/pulumi/pulumi/aws/versions", func(req *http.Request) *http.Response {
		if req.URL.Query().Get("continuationToken") == "a+b&c=d" {
			return response(http.StatusOK, `{"packages":[{"version":"2.0.0"}]}`, nil)
		}
		if req.URL.RawQuery != "" {
			return response(http.StatusBadRequest, "bad token", nil)
		}
		return response(http.StatusOK, `{"packages":[{"version":"1.0.0"}],"continuationToken":"a+b&c=d"}`, nil)
	})

	versions, err := apiWith(httpClient).ListPublishedVersions("pulumi", "pulumi", "aws")

	if err != nil || strings.Join(versions, ",") != "1.0.0,2.0.0" {
		t.Errorf("versions = %v, %v; want both pages", versions, err)
	}
}
