package sync

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/tszlznl/nanoyomi-mygo/internal/backup"
	"github.com/tszlznl/nanoyomi-mygo/internal/store"
)

// Client talks to a SyncYomi server using an API key and gzipped .tachibk payloads.
type Client struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

func NewClient(baseURL, apiKey string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		APIKey:  strings.TrimSpace(apiKey),
		HTTP:    &http.Client{Timeout: 30 * time.Second},
	}
}

// Push encodes the local library as .tachibk and uploads it to SyncYomi's content endpoint.
// SyncYomi's API expects PUT /api/sync/content with a gzipped .tachibk body and Content-Encoding: gzip.
func (c *Client) Push(ctx context.Context, db *store.DB) error {
	if c.BaseURL == "" || c.APIKey == "" {
		return fmt.Errorf("syncyomi URL and API key are required")
	}
	payload, err := backup.EncodeTachibk(db)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, c.BaseURL+"/api/sync/content", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Token", c.APIKey)
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "gzip")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("syncyomi push failed: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

// Pull downloads the latest .tachibk snapshot from GET /api/sync/content and merges it into db.
func (c *Client) Pull(ctx context.Context, db *store.DB) (int, error) {
	if c.BaseURL == "" || c.APIKey == "" {
		return 0, fmt.Errorf("syncyomi URL and API key are required")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/api/sync/content", nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-API-Token", c.APIKey)
	req.Header.Set("Accept-Encoding", "gzip")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return 0, fmt.Errorf("syncyomi pull failed: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var reader io.Reader = resp.Body
	// When we explicitly advertise Accept-Encoding, Go's Transport does not auto-decompress.
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Encoding")), "gzip") {
		gz, err := gzip.NewReader(resp.Body)
		if err != nil {
			return 0, fmt.Errorf("gunzip syncyomi response: %w", err)
		}
		defer gz.Close()
		reader = gz
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return 0, err
	}
	// DecodeTachibk detects gzip framing by magic bytes, so both raw protobuf and gzip-compressed payloads work.
	return backup.DecodeTachibk(db, data)
}
