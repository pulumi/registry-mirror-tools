package registrymirror

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	rmtesting "github.com/pulumi/registry-mirror-tools/pkg/registrymirror/testing"
)

func TestNewAPIClient(t *testing.T) {
	client := NewAPIClient("https://api.example.com", "test-token")
	if client.baseURL != "https://api.example.com" {
		t.Errorf("baseURL = %q, want %q", client.baseURL, "https://api.example.com")
	}
	if client.token != "test-token" {
		t.Errorf("token = %q, want %q", client.token, "test-token")
	}
}

func TestNewAPIClientDefaultURL(t *testing.T) {
	client := NewAPIClient("", "test-token")
	if client.baseURL != "https://api.pulumi.com" {
		t.Errorf("baseURL = %q, want default", client.baseURL)
	}
}

func TestAPIClientCheckVersionExists(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	client := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)

	httpClient.OnGetStatus("/api/registry/packages/pulumi/pulumi/aws/versions/6.0.0", http.StatusOK, nil)
	httpClient.OnGetStatus("/api/registry/packages/pulumi/pulumi/aws/versions/1.0.0", http.StatusNotFound, nil)

	tests := []struct {
		name    string
		version string
		want    bool
		wantErr bool
	}{
		{
			name:    "version exists",
			version: "6.0.0",
			want:    true,
		},
		{
			name:    "version not found",
			version: "1.0.0",
			want:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := client.CheckVersionExists("pulumi", "pulumi", "aws", tt.version)
			if (err != nil) != tt.wantErr {
				t.Errorf("CheckVersionExists() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if got != tt.want {
				t.Errorf("CheckVersionExists() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAPIClientCheckVersionExistsUnexpectedStatus(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	client := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)

	httpClient.OnGetStatus("/api/registry/packages/pulumi/pulumi/aws/versions/1.0.0", http.StatusInternalServerError, nil)

	_, err := client.CheckVersionExists("pulumi", "pulumi", "aws", "1.0.0")
	if err == nil {
		t.Error("CheckVersionExists() expected error for 500")
	}
}

func TestAPIClientStartPublish(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	client := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)

	responseJSON := rmtesting.StartPublishResponseJSON("op-123")
	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/aws/versions", http.StatusOK, []byte(responseJSON))

	resp, err := client.StartPublish("pulumi", "pulumi", "aws", "6.0.0", nil)
	if err != nil {
		t.Fatalf("StartPublish() error = %v", err)
	}

	if resp.OperationID != "op-123" {
		t.Errorf("OperationID = %q, want %q", resp.OperationID, "op-123")
	}
	if resp.UploadURLs.Schema == "" {
		t.Error("UploadURLs.Schema is empty")
	}
}

func TestAPIClientStartPublishWithTimestamp(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	client := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)

	var capturedBody []byte
	httpClient.OnFunc("POST", "/api/registry/packages/pulumi/pulumi/aws/versions", func(req *http.Request) *http.Response {
		capturedBody, _ = io.ReadAll(req.Body)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(rmtesting.StartPublishResponseJSON("op-123"))),
			Header:     make(http.Header),
		}
	})

	ts := int64(1700000000)
	_, err := client.StartPublish("pulumi", "pulumi", "aws", "6.0.0", &ts)
	if err != nil {
		t.Fatalf("StartPublish() error = %v", err)
	}

	if !strings.Contains(string(capturedBody), "publishedAt") {
		t.Error("Request body should contain publishedAt")
	}
}

func TestAPIClientStartPublishConflict(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	client := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)

	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/aws/versions", http.StatusConflict, []byte("already exists"))

	_, err := client.StartPublish("pulumi", "pulumi", "aws", "6.0.0", nil)
	if !errors.Is(err, ErrAlreadyPublished) {
		t.Errorf("StartPublish() error = %v, want ErrAlreadyPublished", err)
	}
}

func TestAPIClientStartPublishError(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	client := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)

	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/aws/versions", http.StatusInternalServerError, []byte("server error"))

	_, err := client.StartPublish("pulumi", "pulumi", "aws", "6.0.0", nil)
	if err == nil {
		t.Error("StartPublish() expected error for 500")
	}
}

func TestAPIClientUploadArtifact(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	client := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)

	httpClient.OnPut("/upload/schema", http.StatusOK, nil)

	err := client.UploadArtifact("https://storage.example.com/upload/schema", []byte(`{"schema": true}`))
	if err != nil {
		t.Errorf("UploadArtifact() error = %v", err)
	}
}

func TestAPIClientUploadArtifactError(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	client := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)

	httpClient.OnPut("/upload/schema", http.StatusInternalServerError, []byte("upload failed"))

	err := client.UploadArtifact("https://storage.example.com/upload/schema", []byte(`{"schema": true}`))
	if err == nil {
		t.Error("UploadArtifact() expected error for 500")
	}
}

func TestAPIClientCompletePublish(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	client := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)

	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/aws/versions/6.0.0/complete", http.StatusOK, nil)

	err := client.CompletePublish("pulumi", "pulumi", "aws", "6.0.0", "op-123")
	if err != nil {
		t.Errorf("CompletePublish() error = %v", err)
	}
}

func TestAPIClientCompletePublishNoContent(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	client := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)

	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/aws/versions/6.0.0/complete", http.StatusNoContent, nil)

	err := client.CompletePublish("pulumi", "pulumi", "aws", "6.0.0", "op-123")
	if err != nil {
		t.Errorf("CompletePublish() error = %v", err)
	}
}

func TestAPIClientCompletePublishCreated(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	client := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)

	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/aws/versions/6.0.0/complete", http.StatusCreated, nil)

	err := client.CompletePublish("pulumi", "pulumi", "aws", "6.0.0", "op-123")
	if err != nil {
		t.Errorf("CompletePublish() error = %v, 201 should be accepted", err)
	}
}

func TestAPIClientCompletePublishError(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	client := NewAPIClientWithHTTPClient("https://api.example.com", "token", httpClient)

	httpClient.OnPost("/api/registry/packages/pulumi/pulumi/aws/versions/6.0.0/complete", http.StatusInternalServerError, []byte("error"))

	err := client.CompletePublish("pulumi", "pulumi", "aws", "6.0.0", "op-123")
	if err == nil {
		t.Error("CompletePublish() expected error for 500")
	}
}

func TestAPIClientAuthHeader(t *testing.T) {
	httpClient := rmtesting.NewFakeHTTPClient()
	client := NewAPIClientWithHTTPClient("https://api.example.com", "my-secret-token", httpClient)

	var capturedAuth string
	httpClient.OnFunc("POST", "/api/registry/packages/pulumi/pulumi/aws/versions", func(req *http.Request) *http.Response {
		capturedAuth = req.Header.Get("Authorization")
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(rmtesting.StartPublishResponseJSON("op-123"))),
			Header:     make(http.Header),
		}
	})

	_, _ = client.StartPublish("pulumi", "pulumi", "aws", "6.0.0", nil)

	if capturedAuth != "token my-secret-token" {
		t.Errorf("Authorization header = %q, want %q", capturedAuth, "token my-secret-token")
	}
}
