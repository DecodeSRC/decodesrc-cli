package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultBaseURL = "https://decodesrc.com"
	UserAgent      = "decodesrc-cli/1.0.0 (+https://decodesrc.com)"
)

// Client talks to the DecodeSRC REST API (/api/v1).
type Client struct {
	BaseURL    string
	APIKey     string
	HTTP       *http.Client
	MaxRetries int
}

// New creates a configured DecodeSRC API client.
func New(baseURL, apiKey string) *Client {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultBaseURL
	}
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		APIKey:  strings.TrimSpace(apiKey),
		HTTP: &http.Client{
			Timeout: 120 * time.Second,
		},
		MaxRetries: 4,
	}
}

// APIError represents an HTTP error returned by DecodeSRC.
type APIError struct {
	StatusCode int
	Message    string
	RetryAfter time.Duration
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("HTTP %d: %s", e.StatusCode, e.Message)
	}
	return fmt.Sprintf("HTTP %d", e.StatusCode)
}

// CreditsResponse is returned by GET /api/v1/credits.
type CreditsResponse struct {
	Credits       int    `json:"credits"`
	PassFilesLeft int    `json:"pass_files_left"`
	PassExpiresAt int64  `json:"pass_expires_at,omitempty"`
	AccessCode    string `json:"access_code,omitempty"`
}

// DetectResponse is returned by POST /api/v1/detect (free, no credits spent).
type DetectResponse struct {
	Encoder    string `json:"encoder"`
	Version    string `json:"version,omitempty"`
	PHPVersion string `json:"php_version,omitempty"`
	Encoded    bool   `json:"encoded"`
	Supported  bool   `json:"supported"`
	Note       string `json:"note,omitempty"`
}

// FileInfo describes an uploaded/decoded file on DecodeSRC.
type FileInfo struct {
	ID         string `json:"id"`
	Name       string `json:"name,omitempty"`
	Status     string `json:"status,omitempty"`
	Encoder    string `json:"encoder,omitempty"`
	PHPVersion string `json:"php_version,omitempty"`
	Error      string `json:"error,omitempty"`
}

// UploadResponse supports both single-file and archive responses from POST /api/v1/upload.
type UploadResponse struct {
	FileInfo
	Files []FileInfo `json:"files,omitempty"`
}

// PHP8PreResponse is returned by POST /api/v1/files/{id}/php8pre.
type PHP8PreResponse struct {
	NeedsChanges bool     `json:"needs_changes"`
	Issues       []string `json:"issues,omitempty"`
	Target       string   `json:"target,omitempty"`
}

// Credits fetches the current balance and active pass quota.
func (c *Client) Credits(ctx context.Context) (*CreditsResponse, error) {
	var out CreditsResponse
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/credits", nil, "", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Detect runs free encoder detection on a local file.
func (c *Client) Detect(ctx context.Context, filePath string) (*DetectResponse, error) {
	var out DetectResponse
	if err := c.uploadMultipart(ctx, "/api/v1/detect", filePath, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Upload uploads a PHP file or archive to DecodeSRC.
func (c *Client) Upload(ctx context.Context, filePath string) (*UploadResponse, error) {
	var out UploadResponse
	if err := c.uploadMultipart(ctx, "/api/v1/upload", filePath, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetFile fetches metadata/status for a file ID.
func (c *Client) GetFile(ctx context.Context, id string) (*FileInfo, error) {
	var out FileInfo
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/files/"+url.PathEscape(id), nil, "", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Decode triggers decoding for a file ID using an idempotency key for safe retries.
func (c *Client) Decode(ctx context.Context, id, idemKey string) (*FileInfo, error) {
	if idemKey == "" {
		idemKey = newIdempotencyKey()
	}
	var out FileInfo
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/files/"+url.PathEscape(id)+"/decode", nil, idemKey, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Download fetches the recovered source code bytes for a decoded file ID.
func (c *Client) Download(ctx context.Context, id string) ([]byte, error) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/files/"+url.PathEscape(id)+"/download", nil, "", "")
}

// PHP8Pre runs free PHP 8 compatibility pre-check on a file ID.
func (c *Client) PHP8Pre(ctx context.Context, id, target string) (*PHP8PreResponse, error) {
	q := ""
	if target != "" {
		q = "?target=" + url.QueryEscape(target)
	}
	var out PHP8PreResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/files/"+url.PathEscape(id)+"/php8pre"+q, nil, "", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PHP8Run executes automated PHP 8 migration for a file ID.
func (c *Client) PHP8Run(ctx context.Context, id, target string) error {
	q := ""
	if target != "" {
		q = "?target=" + url.QueryEscape(target)
	}
	return c.doJSON(ctx, http.MethodPost, "/api/v1/files/"+url.PathEscape(id)+"/php8"+q, nil, newIdempotencyKey(), nil)
}

// PHP8Download downloads the PHP 8 migrated source code bytes.
func (c *Client) PHP8Download(ctx context.Context, id string) ([]byte, error) {
	return c.doRaw(ctx, http.MethodGet, "/api/v1/files/"+url.PathEscape(id)+"/php8dl", nil, "", "")
}

func (c *Client) uploadMultipart(ctx context.Context, path, filePath string, out any) error {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return fmt.Errorf("read %s: %w", filePath, err)
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", filepath.Base(filePath))
	if err != nil {
		return err
	}
	if _, err := part.Write(data); err != nil {
		return err
	}
	if err := mw.Close(); err != nil {
		return err
	}
	raw, err := c.doRaw(ctx, http.MethodPost, path, body.Bytes(), mw.FormDataContentType(), "")
	if err != nil {
		return err
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}

func (c *Client) doJSON(ctx context.Context, method, path string, payload any, idemKey string, out any) error {
	var body []byte
	var ct string
	if payload != nil {
		var err error
		body, err = json.Marshal(payload)
		if err != nil {
			return err
		}
		ct = "application/json"
	}
	raw, err := c.doRaw(ctx, method, path, body, ct, idemKey)
	if err != nil {
		return err
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("decode json: %w", err)
		}
	}
	return nil
}

func (c *Client) doRaw(ctx context.Context, method, path string, body []byte, contentType, idemKey string) ([]byte, error) {
	if c.APIKey == "" {
		return nil, errors.New("API key is required (run `decodesrc auth <key>` or set DECODESRC_API_KEY)")
	}
	endpoint := c.BaseURL + path
	attempts := c.MaxRetries + 1
	if attempts < 1 {
		attempts = 1
	}

	var lastErr error
	for i := 0; i < attempts; i++ {
		var rdr io.Reader
		if body != nil {
			rdr = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, endpoint, rdr)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
		req.Header.Set("User-Agent", UserAgent)
		req.Header.Set("Accept", "application/json")
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		if idemKey != "" {
			req.Header.Set("Idempotency-Key", idemKey)
		}

		resp, err := c.HTTP.Do(req)
		if err != nil {
			lastErr = err
			if i+1 < attempts {
				if sleepErr := sleepCtx(ctx, backoff(i)); sleepErr != nil {
					return nil, sleepErr
				}
				continue
			}
			return nil, err
		}

		respBody, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return respBody, nil
		}

		apiErr := parseAPIError(resp.StatusCode, resp.Header.Get("Retry-After"), respBody)
		lastErr = apiErr

		retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		if retryable && i+1 < attempts {
			wait := apiErr.RetryAfter
			if wait <= 0 {
				wait = backoff(i)
			}
			if sleepErr := sleepCtx(ctx, wait); sleepErr != nil {
				return nil, sleepErr
			}
			continue
		}
		return nil, apiErr
	}
	return nil, lastErr
}

func parseAPIError(status int, retryAfterHdr string, body []byte) *APIError {
	e := &APIError{StatusCode: status}
	if sec, err := strconv.Atoi(strings.TrimSpace(retryAfterHdr)); err == nil && sec > 0 {
		e.RetryAfter = time.Duration(sec) * time.Second
	}
	var obj struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &obj) == nil {
		if obj.Error != "" {
			e.Message = obj.Error
		} else if obj.Message != "" {
			e.Message = obj.Message
		}
	}
	if e.Message == "" {
		e.Message = strings.TrimSpace(string(body))
	}
	return e
}

func backoff(attempt int) time.Duration {
	d := time.Duration(1<<uint(attempt)) * 500 * time.Millisecond
	if d > 8*time.Second {
		return 8 * time.Second
	}
	return d
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func newIdempotencyKey() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return "cli-" + hex.EncodeToString(b[:])
}
