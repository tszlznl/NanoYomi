package host

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestLiveHostContracts runs opt-in against a real built JVM yomi-host:
//
//	NANO_E2E_HOST=/path/to/yomi-host NANO_E2E_JAR=/path/to/extension.jar \
//	  go test -run TestLiveHostContracts -v ./internal/host/
//
// It exercises the real Inspect (key/pkg), Load (string source IDs), Download (numeric progress
// token -> numeric progress push events) and SetCookies/Cookies contracts over NDJSON, using a
// loopback HTTP server so no external site traffic is required.
func TestLiveHostContracts(t *testing.T) {
	launcher := os.Getenv("NANO_E2E_HOST")
	jar := os.Getenv("NANO_E2E_JAR")
	if launcher == "" || jar == "" {
		t.Skip("set NANO_E2E_HOST and NANO_E2E_JAR to run live JVM host integration test")
	}

	dataDir := t.TempDir()
	client, err := Start(launcher, dataDir)
	if err != nil {
		t.Fatalf("start live host: %v", err)
	}
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	info, err := client.Inspect(ctx, jar)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if info.SigningKey == "" || info.Package == "" {
		t.Fatalf("Inspect returned empty signingKey/pkg: %+v", info)
	}
	t.Logf("Inspect OK: pkg=%s name=%s key=%s", info.Package, info.Name, info.SigningKey)

	sources, err := client.Load(ctx, jar, info.SigningKey)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(sources) == 0 || sources[0].ID <= 0 || sources[0].Name == "" {
		t.Fatalf("Load returned invalid sources: %+v", sources)
	}
	t.Logf("Load OK: %d sources, first id=%d name=%s", len(sources), sources[0].ID, sources[0].Name)

	// Serve a large enough payload to trigger chunked progress percentages over loopback.
	body := make([]byte, 512*1024)
	for i := range body {
		body[i] = byte(i % 251)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	var pcts []int
	dlPath, err := client.Download(ctx, sources[0].ID, nil, srv.URL+"/img.png", func(pct int) {
		pcts = append(pcts, pct)
	})
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	if dlPath == "" || !strings.HasSuffix(dlPath, ".bin") {
		t.Fatalf("unexpected downloaded temp path: %q", dlPath)
	}
	if _, err := os.Stat(dlPath); err != nil {
		t.Fatalf("downloaded file missing: %v", err)
	}
	_ = os.Remove(dlPath)
	if len(pcts) == 0 || pcts[len(pcts)-1] != 100 {
		t.Fatalf("expected numeric progress callbacks reaching 100, got %v", pcts)
	}
	t.Logf("Download + numeric progress OK: %d callbacks, last=%d%%", len(pcts), pcts[len(pcts)-1])

	if err := client.SetCookies(ctx, "https://example.com", []string{"foo=bar; Path=/; Secure"}); err != nil {
		t.Fatalf("SetCookies: %v", err)
	}
	cookies, err := client.Cookies(ctx, "https://example.com")
	if err != nil {
		t.Fatalf("Cookies: %v", err)
	}
	found := false
	for _, c := range cookies {
		if strings.HasPrefix(c, "foo=bar") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected cookie foo=bar in host jar, got %v", cookies)
	}
	t.Log("SetCookies/Cookies string-list contract OK")
}
