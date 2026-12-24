package downloads

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/tszlznl/nanoyomi-mygo/internal/host"
)

type fakeDownloader struct {
	dir string
}

func (f *fakeDownloader) Pages(_ context.Context, _ int64, _ host.Chapter) ([]host.Page, error) {
	return []host.Page{{Index: 0}, {Index: 1}}, nil
}

func (f *fakeDownloader) Download(_ context.Context, _ int64, page *host.Page, _ string, _ func(int)) (string, error) {
	// Simulate JVM host temp filenames (.bin) with real image magic headers.
	p := filepath.Join(f.dir, "img1.bin")
	payload := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, []byte("jpeg-body")...)
	if page.Index == 1 {
		p = filepath.Join(f.dir, "img2.bin")
		payload = append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}, []byte("png-body")...)
	}
	if err := os.WriteFile(p, payload, 0o644); err != nil {
		return "", err
	}
	return p, nil
}

func TestDownloadChapterCBZAndOfflineExtract(t *testing.T) {
	dir := t.TempDir()
	dl := &fakeDownloader{dir: dir}
	downloadsDir := filepath.Join(dir, "downloads")

	var calls int
	outPath, err := DownloadChapterCBZ(
		context.Background(),
		dl,
		1,
		"Test/Series",
		host.Chapter{URL: "/c1", Name: "Ch. 01: Intro"},
		downloadsDir,
		func(done, total int) { calls++ },
	)
	if err != nil {
		t.Fatalf("DownloadChapterCBZ: %v", err)
	}
	if calls != 2 {
		t.Fatalf("expected 2 progress calls, got %d", calls)
	}
	wantPath := CBZPath(downloadsDir, "Test/Series", host.Chapter{Name: "Ch. 01: Intro"})
	if outPath != wantPath {
		t.Fatalf("CBZPath mismatch: got %s want %s", outPath, wantPath)
	}

	zr, err := zip.OpenReader(outPath)
	if err != nil {
		t.Fatalf("open cbz: %v", err)
	}
	if len(zr.File) != 2 || zr.File[0].Name != "0001.jpg" || zr.File[1].Name != "0002.png" {
		t.Fatalf("unexpected cbz entries: %+v", zr.File)
	}
	zr.Close()

	// Offline reader path extraction produces ordered local image files.
	files, err := ExtractCBZ(outPath, filepath.Join(dir, "extracted"))
	if err != nil {
		t.Fatalf("ExtractCBZ: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("expected 2 extracted pages, got %d", len(files))
	}
	for i, f := range files {
		st, err := os.Stat(f)
		if err != nil || st.Size() == 0 {
			t.Fatalf("extracted file %d invalid: %v", i, err)
		}
	}
	// Second extraction reuses cached pages.
	if _, err := ExtractCBZ(outPath, filepath.Join(dir, "extracted")); err != nil {
		t.Fatalf("re-extract cbz: %v", err)
	}
}

func TestImageExtFromBytesWebP(t *testing.T) {
	h := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8 "), make([]byte, 16)...)
	if ext := imageExtFromBytes(h); ext != ".webp" {
		t.Fatalf("expected .webp, got %q", ext)
	}
}
