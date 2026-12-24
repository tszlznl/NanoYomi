package gui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/tszlznl/nanoyomi-mygo/internal/host"
	"github.com/tszlznl/nanoyomi-mygo/internal/store"
)

func TestBitmapLRUEviction(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}

	a := &App{bitmaps: make(map[string]*ui.Bitmap), pageFiles: make(map[string]string)}
	for i := range maxCachedBitmaps + 15 {
		p := filepath.Join(dir, "p"+string(rune('A'+i%26))+string(rune('0'+i/26))+".png")
		if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := a.loadBitmapFromFile(p); err != nil {
			t.Fatalf("loadBitmapFromFile: %v", err)
		}
		a.pageFiles["k"+p] = p
	}
	if len(a.bitmaps) != maxCachedBitmaps {
		t.Fatalf("expected LRU capped at %d bitmaps, got %d", maxCachedBitmaps, len(a.bitmaps))
	}
	if len(a.bmLRU) != maxCachedBitmaps {
		t.Fatalf("expected bmLRU length %d, got %d", maxCachedBitmaps, len(a.bmLRU))
	}
}

func TestCookieHeaderConversions(t *testing.T) {
	ck, ok := parseSetCookie("cf_clearance=abc123; Path=/; Domain=.example.com; Secure; HttpOnly", "https://www.example.com/manga")
	if !ok || ck.Name != "cf_clearance" || ck.Value != "abc123" || !ck.Secure || !ck.HTTPOnly {
		t.Fatalf("unexpected parsed cookie: %+v ok=%v", ck, ok)
	}
	raw := formatSetCookie("https://www.example.com/manga", ck)
	if raw == "" || !bytes.Contains([]byte(raw), []byte("Domain=.example.com")) {
		t.Fatalf("expected domain on matching host, got %q", raw)
	}

	// Cross-domain cookie domain must be omitted so OkHttp Cookie.parse(url, ...) does not reject it.
	foreign := ck
	foreign.Domain = ".other-site.org"
	rawForeign := formatSetCookie("https://www.example.com/", foreign)
	if bytes.Contains([]byte(rawForeign), []byte("Domain=")) {
		t.Fatalf("expected foreign Domain attribute dropped, got %q", rawForeign)
	}
}

func TestCompletedChapterProgress(t *testing.T) {
	chapters := []host.Chapter{
		{URL: "/c1", ChapterNumber: 1},
		{URL: "/c2", ChapterNumber: 2},
		{URL: "/c3", ChapterNumber: 2.5},
	}
	prog := map[string]store.ProgressRecord{
		"/c1": {Completed: true},
		"/c2": {Completed: true},
		"/c3": {Completed: false},
	}
	if got := completedChapterProgress(chapters, prog); got != 2 {
		t.Fatalf("expected 2 completed chapters, got %d", got)
	}
	// Unknown chapter numbers fall back to count of completed chapters.
	for i := range chapters {
		chapters[i].ChapterNumber = 0
	}
	prog["/c3"] = store.ProgressRecord{Completed: true}
	if got := completedChapterProgress(chapters, prog); got != 3 {
		t.Fatalf("expected 3 by completed count fallback, got %d", got)
	}
}
