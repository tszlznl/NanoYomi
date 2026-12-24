package downloads

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/tszlznl/nanoyomi-mygo/internal/host"
)

// PageDownloader abstracts host.Client.Pages and host.Client.Download for testing.
type PageDownloader interface {
	Pages(ctx context.Context, sourceID int64, chapter host.Chapter) ([]host.Page, error)
	Download(ctx context.Context, sourceID int64, page *host.Page, rawURL string, onProgress func(pct int)) (string, error)
}

// CBZPath returns the canonical offline CBZ location for a series chapter.
func CBZPath(downloadsDir, seriesTitle string, ch host.Chapter) string {
	return filepath.Join(downloadsDir, sanitizeName(seriesTitle), sanitizeName(ch.Name)+".cbz")
}

// DownloadChapterCBZ downloads every page of a chapter through the host and packs them into an atomic .cbz file.
func DownloadChapterCBZ(ctx context.Context, dl PageDownloader, sourceID int64, seriesTitle string, ch host.Chapter, downloadsDir string, onProgress func(done, total int)) (string, error) {
	pages, err := dl.Pages(ctx, sourceID, ch)
	if err != nil {
		return "", fmt.Errorf("fetch pages: %w", err)
	}
	if len(pages) == 0 {
		return "", fmt.Errorf("chapter %q has no pages", ch.Name)
	}

	outPath := CBZPath(downloadsDir, seriesTitle, ch)
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return "", err
	}
	tmpPath := outPath + ".tmp"

	f, err := os.Create(tmpPath)
	if err != nil {
		return "", err
	}
	zw := zip.NewWriter(f)

	cleanup := func() {
		_ = zw.Close()
		_ = f.Close()
		_ = os.Remove(tmpPath)
	}

	for i := range pages {
		if ctx.Err() != nil {
			cleanup()
			return "", ctx.Err()
		}

		p := pages[i]
		srcPath, err := dl.Download(ctx, sourceID, &p, "", nil)
		if err != nil {
			cleanup()
			return "", fmt.Errorf("download page %d: %w", i+1, err)
		}

		// Host writes temp files named img*.bin; pick the real image extension from magic bytes.
		ext := detectImageExt(srcPath)
		if ext == "" {
			if origExt := strings.ToLower(filepath.Ext(p.ImageURL)); isImageExt(origExt) {
				ext = origExt
			} else {
				ext = ".jpg"
			}
		}
		entryName := fmt.Sprintf("%04d%s", i+1, ext)

		if err := addFileToZip(zw, srcPath, entryName); err != nil {
			cleanup()
			return "", err
		}
		// Best-effort removal of the host's temporary image file now that it is in the archive.
		_ = os.Remove(srcPath)
		if onProgress != nil {
			onProgress(i+1, len(pages))
		}
	}

	if err := zw.Close(); err != nil {
		cleanup()
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return outPath, nil
}

// ExtractCBZ extracts sorted image entries of a CBZ into destDir (skipping already extracted pages of the same size)
// and returns the ordered local image file paths for the reader.
func ExtractCBZ(cbzPath, destDir string) ([]string, error) {
	zr, err := zip.OpenReader(cbzPath)
	if err != nil {
		return nil, fmt.Errorf("open cbz: %w", err)
	}
	defer zr.Close()

	files := make([]*zip.File, 0, len(zr.File))
	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			continue
		}
		files = append(files, zf)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	if len(files) == 0 {
		return nil, fmt.Errorf("cbz %q contains no pages", cbzPath)
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, err
	}

	paths := make([]string, 0, len(files))
	for i, zf := range files {
		ext := strings.ToLower(filepath.Ext(zf.Name))
		if !isImageExt(ext) {
			ext = ".jpg"
		}
		dst := filepath.Join(destDir, fmt.Sprintf("%04d%s", i+1, ext))
		if st, err := os.Stat(dst); err == nil && st.Size() == int64(zf.UncompressedSize64) && st.Size() > 0 {
			paths = append(paths, dst)
			continue
		}
		src, err := zf.Open()
		if err != nil {
			return nil, err
		}
		tmp := dst + ".tmp"
		out, err := os.Create(tmp)
		if err != nil {
			src.Close()
			return nil, err
		}
		_, err = io.Copy(out, src)
		src.Close()
		closeErr := out.Close()
		if err != nil || closeErr != nil {
			_ = os.Remove(tmp)
			if err != nil {
				return nil, err
			}
			return nil, closeErr
		}
		if err := os.Rename(tmp, dst); err != nil {
			return nil, err
		}
		paths = append(paths, dst)
	}
	return paths, nil
}

func detectImageExt(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	var hdr [32]byte
	n, _ := io.ReadFull(f, hdr[:])
	return imageExtFromBytes(hdr[:n])
}

func imageExtFromBytes(b []byte) string {
	switch {
	case len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return ".jpg"
	case len(b) >= 8 && bytes.Equal(b[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}):
		return ".png"
	case len(b) >= 6 && (string(b[:6]) == "GIF87a" || string(b[:6]) == "GIF89a"):
		return ".gif"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return ".webp"
	case len(b) >= 2 && string(b[:2]) == "BM":
		return ".bmp"
	case len(b) >= 12 && string(b[4:8]) == "ftyp" && (string(b[8:12]) == "avif" || string(b[8:12]) == "mif1"):
		return ".avif"
	}
	return ""
}

func isImageExt(ext string) bool {
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp", ".avif":
		return true
	}
	return false
}

func addFileToZip(zw *zip.Writer, srcPath, entryName string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()

	// Images are already compressed, so Store avoids wasted CPU.
	hdr := &zip.FileHeader{
		Name:   entryName,
		Method: zip.Store,
	}
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, src)
	return err
}

func sanitizeName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "untitled"
	}
	replacer := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_")
	return replacer.Replace(s)
}
