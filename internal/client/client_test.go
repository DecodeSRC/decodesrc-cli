package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newTestClient(h http.HandlerFunc) *Client {
	c := New("https://api.test", "src_testkey")
	c.HTTP = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			h(rec, r)
			return rec.Result(), nil
		}),
	}
	return c
}

func TestCreditsAndAuthHeader(t *testing.T) {
	c := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/credits" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer src_testkey" {
			t.Fatalf("unexpected auth header: %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(CreditsResponse{Credits: 42, PassFilesLeft: 10})
	})

	res, err := c.Credits(context.Background())
	if err != nil {
		t.Fatalf("Credits error: %v", err)
	}
	if res.Credits != 42 || res.PassFilesLeft != 10 {
		t.Fatalf("unexpected credits: %+v", res)
	}
}

func TestDecodeRetryAfter429AndIdempotency(t *testing.T) {
	var calls atomic.Int32
	var seenKey string

	c := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		key := r.Header.Get("Idempotency-Key")
		if key == "" {
			t.Fatal("missing Idempotency-Key header")
		}
		if seenKey == "" {
			seenKey = key
		} else if seenKey != key {
			t.Fatalf("Idempotency-Key changed across retry: %q vs %q", seenKey, key)
		}
		if n == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"rate limited"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(FileInfo{ID: "abc123", Status: "decoded"})
	})
	c.MaxRetries = 2
	info, err := c.Decode(context.Background(), "abc123", "")
	if err != nil {
		t.Fatalf("Decode error: %v", err)
	}
	if info.Status != "decoded" || calls.Load() != 2 {
		t.Fatalf("unexpected result: info=%+v calls=%d", info, calls.Load())
	}
}

func TestDetectAndUploadMultipart(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "sample.php")
	if err := os.WriteFile(tmp, []byte("<?php echo 'hello';\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	c := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		f, hdr, err := r.FormFile("file")
		if err != nil {
			t.Fatalf("FormFile error: %v", err)
		}
		f.Close()
		if hdr.Filename != "sample.php" {
			t.Fatalf("unexpected filename: %s", hdr.Filename)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/detect":
			_ = json.NewEncoder(w).Encode(DetectResponse{Encoder: "ionCube", Encoded: true, Supported: true})
		case "/api/v1/upload":
			_ = json.NewEncoder(w).Encode(UploadResponse{FileInfo: FileInfo{ID: "f99", Status: "uploaded"}})
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	})

	det, err := c.Detect(context.Background(), tmp)
	if err != nil || !det.Encoded || det.Encoder != "ionCube" {
		t.Fatalf("Detect failed: %+v err=%v", det, err)
	}
	up, err := c.Upload(context.Background(), tmp)
	if err != nil || up.ID != "f99" {
		t.Fatalf("Upload failed: %+v err=%v", up, err)
	}
}
