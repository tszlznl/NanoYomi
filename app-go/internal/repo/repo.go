package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Entry represents an extension entry in a Mihon/Tachiyomi index.min.json repository.
type Entry struct {
	Name    string `json:"name"`
	Pkg     string `json:"pkg"`
	APK     string `json:"apk"`
	Lang    string `json:"lang"`
	Code    int    `json:"code"`
	Version string `json:"version"`
	NSFW    int    `json:"nsfw"`
}

var httpClient = &http.Client{Timeout: 30 * time.Second}

// FetchIndex downloads and parses a Mihon/Tachiyomi repository index.min.json.
func FetchIndex(ctx context.Context, indexURL string) ([]Entry, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, indexURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch repo index %s: HTTP %d", indexURL, resp.StatusCode)
	}

	var entries []Entry
	if err := json.NewDecoder(resp.Body).Decode(&entries); err != nil {
		return nil, fmt.Errorf("decode repo index: %w", err)
	}
	return entries, nil
}

// DownloadExtension fetches an extension archive from a repository into destDir atomically.
func DownloadExtension(ctx context.Context, indexURL, fileName, destDir string) (string, error) {
	base := indexURL
	if idx := strings.LastIndex(base, "/"); idx > 0 {
		base = base[:idx]
	}
	dlURL := strings.TrimRight(base, "/") + "/apk/" + fileName

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download extension %s: HTTP %d", dlURL, resp.StatusCode)
	}

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}
	dstPath := filepath.Join(destDir, filepath.Base(fileName))
	tmpPath := dstPath + ".part"

	f, err := os.Create(tmpPath)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return dstPath, nil
}
