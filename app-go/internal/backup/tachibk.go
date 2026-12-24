package backup

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"sort"

	"github.com/tszlznl/nanoyomi-mygo/internal/host"
	"github.com/tszlznl/nanoyomi-mygo/internal/store"
)

// Protobuf wire types
const (
	wireVarint = 0
	wireBytes  = 2
	wire32Bit  = 5
)

// ExportTachibk writes the local library and chapter progress into a Mihon-compatible
// gzip-compressed Protobuf .tachibk archive.
func ExportTachibk(db *store.DB, outPath string) error {
	payload, err := EncodeTachibk(db)
	if err != nil {
		return err
	}
	tmp := outPath + ".tmp"
	if err := os.WriteFile(tmp, payload, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, outPath)
}

// EncodeTachibk returns the gzip-compressed Protobuf bytes of the library.
func EncodeTachibk(db *store.DB) ([]byte, error) {
	seriesList, err := db.ListLibrary()
	if err != nil {
		return nil, err
	}

	var root bytes.Buffer
	for _, s := range seriesList {
		progMap, _ := db.GetProgress(s.ID)
		hiddenMap, _ := db.ListHiddenScanlators(s.ID)
		mBytes := encodeBackupManga(s, progMap, hiddenMap)
		writeTag(&root, 1, wireBytes)
		writeBytes(&root, mBytes)
	}

	var gzBuf bytes.Buffer
	zw := gzip.NewWriter(&gzBuf)
	if _, err := zw.Write(root.Bytes()); err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return gzBuf.Bytes(), nil
}

// ImportTachibk reads a Mihon .tachibk file and restores series and chapter progress into db.
func ImportTachibk(db *store.DB, inPath string) (int, error) {
	data, err := os.ReadFile(inPath)
	if err != nil {
		return 0, err
	}
	return DecodeTachibk(db, data)
}

// DecodeTachibk decodes gzip-compressed (or already-decompressed raw Protobuf) .tachibk bytes into db
// and returns the number of restored series.
func DecodeTachibk(db *store.DB, data []byte) (int, error) {
	var raw []byte
	if len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b {
		zr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return 0, fmt.Errorf("gunzip tachibk: %w", err)
		}
		defer zr.Close()
		raw, err = io.ReadAll(zr)
		if err != nil {
			return 0, fmt.Errorf("read tachibk: %w", err)
		}
	} else {
		raw = data
	}

	count := 0
	pos := 0
	for pos < len(raw) {
		fieldNum, wireType, n, err := readTag(raw[pos:])
		if err != nil {
			return count, err
		}
		pos += n

		switch {
		case fieldNum == 1 && wireType == wireBytes:
			b, n, err := readBytes(raw[pos:])
			if err != nil {
				return count, err
			}
			pos += n
			if err := restoreBackupManga(db, b); err != nil {
				return count, err
			}
			count++
		default:
			skip, err := skipField(raw[pos:], wireType)
			if err != nil {
				return count, err
			}
			pos += skip
		}
	}
	return count, nil
}

func encodeBackupManga(s store.SeriesRecord, prog map[string]store.ProgressRecord, hiddenMap map[string]bool) []byte {
	var b bytes.Buffer
	writeVarintField(&b, 1, uint64(s.SourceID))
	writeStringField(&b, 2, s.URL)
	writeStringField(&b, 3, s.Title)
	writeStringField(&b, 4, s.Manga.Artist)
	writeStringField(&b, 5, s.Manga.Author)
	writeStringField(&b, 6, s.Manga.Description)
	for _, g := range s.Manga.Genre {
		writeStringField(&b, 7, g)
	}
	if s.Manga.Status != 0 {
		writeVarintField(&b, 8, uint64(s.Manga.Status))
	}
	writeStringField(&b, 9, s.Manga.ThumbnailURL)

	var names []string
	for name, hidden := range hiddenMap {
		if hidden && name != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		writeStringField(&b, 108, name)
	}

	for _, ch := range s.Chapters {
		chBytes := encodeBackupChapter(ch, prog[ch.URL])
		writeTag(&b, 16, wireBytes)
		writeBytes(&b, chBytes)
	}
	return b.Bytes()
}

func encodeBackupChapter(ch host.Chapter, pr store.ProgressRecord) []byte {
	var b bytes.Buffer
	writeStringField(&b, 1, ch.URL)
	writeStringField(&b, 2, ch.Name)
	writeStringField(&b, 3, ch.Scanlator)
	if pr.Completed {
		writeVarintField(&b, 4, 1)
	}
	if pr.PageIndex > 0 {
		writeVarintField(&b, 6, uint64(pr.PageIndex))
	}
	if ch.DateUpload != 0 {
		writeVarintField(&b, 8, uint64(ch.DateUpload))
	}
	if ch.ChapterNumber != 0 {
		writeTag(&b, 9, wire32Bit)
		var fbuf [4]byte
		binary.LittleEndian.PutUint32(fbuf[:], math.Float32bits(float32(ch.ChapterNumber)))
		b.Write(fbuf[:])
	}
	return b.Bytes()
}

type decodedChapter struct {
	ch        host.Chapter
	read      bool
	pageIndex int
}

func restoreBackupManga(db *store.DB, data []byte) error {
	var sourceID int64
	var m host.Manga
	var chapters []decodedChapter
	var excludedScanlators []string

	pos := 0
	for pos < len(data) {
		fieldNum, wireType, n, err := readTag(data[pos:])
		if err != nil {
			return err
		}
		pos += n

		switch {
		case fieldNum == 1 && wireType == wireVarint:
			v, n, err := readVarint(data[pos:])
			if err != nil {
				return err
			}
			pos += n
			sourceID = int64(v)
		case fieldNum == 2 && wireType == wireBytes:
			s, n, err := readString(data[pos:])
			if err != nil {
				return err
			}
			pos += n
			m.URL = s
		case fieldNum == 3 && wireType == wireBytes:
			s, n, err := readString(data[pos:])
			if err != nil {
				return err
			}
			pos += n
			m.Title = s
		case fieldNum == 4 && wireType == wireBytes:
			s, n, err := readString(data[pos:])
			if err != nil {
				return err
			}
			pos += n
			m.Artist = s
		case fieldNum == 5 && wireType == wireBytes:
			s, n, err := readString(data[pos:])
			if err != nil {
				return err
			}
			pos += n
			m.Author = s
		case fieldNum == 6 && wireType == wireBytes:
			s, n, err := readString(data[pos:])
			if err != nil {
				return err
			}
			pos += n
			m.Description = s
		case fieldNum == 7 && wireType == wireBytes:
			s, n, err := readString(data[pos:])
			if err != nil {
				return err
			}
			pos += n
			m.Genre = append(m.Genre, s)
		case fieldNum == 8 && wireType == wireVarint:
			v, n, err := readVarint(data[pos:])
			if err != nil {
				return err
			}
			pos += n
			m.Status = int(v)
		case fieldNum == 9 && wireType == wireBytes:
			s, n, err := readString(data[pos:])
			if err != nil {
				return err
			}
			pos += n
			m.ThumbnailURL = s
		case fieldNum == 16 && wireType == wireBytes:
			cb, n, err := readBytes(data[pos:])
			if err != nil {
				return err
			}
			pos += n
			dc, err := decodeBackupChapter(cb)
			if err != nil {
				return err
			}
			chapters = append(chapters, dc)
		case fieldNum == 108 && wireType == wireBytes:
			s, n, err := readString(data[pos:])
			if err != nil {
				return err
			}
			pos += n
			if s != "" {
				excludedScanlators = append(excludedScanlators, s)
			}
		default:
			skip, err := skipField(data[pos:], wireType)
			if err != nil {
				return err
			}
			pos += skip
		}
	}

	if m.URL == "" {
		return nil
	}

	hostChapters := make([]host.Chapter, 0, len(chapters))
	for _, dc := range chapters {
		hostChapters = append(hostChapters, dc.ch)
	}
	inLib := true
	id, err := db.UpsertSeries(sourceID, m, hostChapters, &inLib)
	if err != nil {
		return err
	}
	for _, dc := range chapters {
		if dc.read || dc.pageIndex > 0 {
			_ = db.SaveProgress(id, dc.ch.URL, max(dc.pageIndex, 0), dc.read)
		}
	}
	for _, name := range excludedScanlators {
		_ = db.SetScanlatorHidden(id, name, true)
	}
	return nil
}

func decodeBackupChapter(data []byte) (decodedChapter, error) {
	var dc decodedChapter
	pos := 0
	for pos < len(data) {
		fieldNum, wireType, n, err := readTag(data[pos:])
		if err != nil {
			return dc, err
		}
		pos += n

		switch {
		case fieldNum == 1 && wireType == wireBytes:
			s, n, err := readString(data[pos:])
			if err != nil {
				return dc, err
			}
			pos += n
			dc.ch.URL = s
		case fieldNum == 2 && wireType == wireBytes:
			s, n, err := readString(data[pos:])
			if err != nil {
				return dc, err
			}
			pos += n
			dc.ch.Name = s
		case fieldNum == 3 && wireType == wireBytes:
			s, n, err := readString(data[pos:])
			if err != nil {
				return dc, err
			}
			pos += n
			dc.ch.Scanlator = s
		case fieldNum == 4 && wireType == wireVarint:
			v, n, err := readVarint(data[pos:])
			if err != nil {
				return dc, err
			}
			pos += n
			dc.read = v != 0
		case fieldNum == 6 && wireType == wireVarint:
			v, n, err := readVarint(data[pos:])
			if err != nil {
				return dc, err
			}
			pos += n
			dc.pageIndex = int(v)
		case fieldNum == 8 && wireType == wireVarint:
			v, n, err := readVarint(data[pos:])
			if err != nil {
				return dc, err
			}
			pos += n
			dc.ch.DateUpload = int64(v)
		case fieldNum == 9 && wireType == wire32Bit:
			if len(data[pos:]) < 4 {
				return dc, io.ErrUnexpectedEOF
			}
			bits := binary.LittleEndian.Uint32(data[pos : pos+4])
			dc.ch.ChapterNumber = float64(math.Float32frombits(bits))
			pos += 4
		default:
			skip, err := skipField(data[pos:], wireType)
			if err != nil {
				return dc, err
			}
			pos += skip
		}
	}
	return dc, nil
}

// --- minimal protobuf wire helpers ---

func writeTag(w *bytes.Buffer, fieldNum uint64, wireType uint64) {
	writeVarint(w, (fieldNum<<3)|wireType)
}

func writeVarint(w *bytes.Buffer, v uint64) {
	var buf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(buf[:], v)
	w.Write(buf[:n])
}

func writeVarintField(w *bytes.Buffer, fieldNum uint64, v uint64) {
	writeTag(w, fieldNum, wireVarint)
	writeVarint(w, v)
}

func writeStringField(w *bytes.Buffer, fieldNum uint64, s string) {
	if s == "" {
		return
	}
	writeTag(w, fieldNum, wireBytes)
	writeBytes(w, []byte(s))
}

func writeBytes(w *bytes.Buffer, b []byte) {
	writeVarint(w, uint64(len(b)))
	w.Write(b)
}

func readVarint(b []byte) (uint64, int, error) {
	v, n := binary.Uvarint(b)
	if n <= 0 {
		return 0, 0, errors.New("invalid protobuf varint")
	}
	return v, n, nil
}

func readTag(b []byte) (uint64, uint64, int, error) {
	v, n, err := readVarint(b)
	if err != nil {
		return 0, 0, 0, err
	}
	return v >> 3, v & 0x7, n, nil
}

func readBytes(b []byte) ([]byte, int, error) {
	l, n, err := readVarint(b)
	if err != nil {
		return nil, 0, err
	}
	end := n + int(l)
	if end > len(b) || int(l) < 0 {
		return nil, 0, io.ErrUnexpectedEOF
	}
	return b[n:end], end, nil
}

func readString(b []byte) (string, int, error) {
	raw, n, err := readBytes(b)
	return string(raw), n, err
}

func skipField(b []byte, wireType uint64) (int, error) {
	switch wireType {
	case wireVarint:
		_, n, err := readVarint(b)
		return n, err
	case 1: // 64-bit
		if len(b) < 8 {
			return 0, io.ErrUnexpectedEOF
		}
		return 8, nil
	case wireBytes:
		_, n, err := readBytes(b)
		return n, err
	case wire32Bit:
		if len(b) < 4 {
			return 0, io.ErrUnexpectedEOF
		}
		return 4, nil
	default:
		return 0, fmt.Errorf("unsupported protobuf wire type %d", wireType)
	}
}
