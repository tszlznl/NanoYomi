package backup

import (
	"bytes"
	"compress/gzip"
	"path/filepath"
	"testing"

	"github.com/tszlznl/nanoyomi-mygo/internal/host"
	"github.com/tszlznl/nanoyomi-mygo/internal/store"
)

func TestTachibkExcludedScanlatorsAndProgressRoundTrip(t *testing.T) {
	db1, err := store.Open(filepath.Join(t.TempDir(), "src.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db1.Close()

	inLib := true
	id, err := db1.UpsertSeries(777, host.Manga{URL: "/m/a", Title: "BackupSeries"}, []host.Chapter{
		{URL: "/c/2", Name: "2", Scanlator: "Alpha", ChapterNumber: 2},
		{URL: "/c/1", Name: "1", Scanlator: "Beta", ChapterNumber: 1},
	}, &inLib)
	if err != nil {
		t.Fatal(err)
	}
	if err := db1.SetScanlatorHidden(id, "Alpha", true); err != nil {
		t.Fatal(err)
	}
	if err := db1.SetScanlatorHidden(id, "Beta", true); err != nil {
		t.Fatal(err)
	}
	if err := db1.SaveProgress(id, "/c/2", 5, false); err != nil {
		t.Fatal(err)
	}

	compressed, err := EncodeTachibk(db1)
	if err != nil {
		t.Fatal(err)
	}

	// Export must emit BackupManga.excludedScanlators (field 108) after gunzipping.
	gz, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		t.Fatal(err)
	}
	var raw bytes.Buffer
	if _, err := raw.ReadFrom(gz); err != nil {
		t.Fatal(err)
	}
	gz.Close()

	db2, err := store.Open(filepath.Join(t.TempDir(), "dst.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()

	n, err := DecodeTachibk(db2, compressed)
	if err != nil || n != 1 {
		t.Fatalf("DecodeTachibk got n=%d err=%v", n, err)
	}

	lib, err := db2.ListLibrary()
	if err != nil || len(lib) != 1 {
		t.Fatalf("expected 1 restored series, got %d err=%v", len(lib), err)
	}
	hidden, err := db2.ListHiddenScanlators(lib[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if !hidden["Alpha"] || !hidden["Beta"] {
		t.Fatalf("expected excludedScanlators Alpha and Beta restored, got %v", hidden)
	}
	prog, err := db2.GetProgress(lib[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if prog["/c/2"].PageIndex != 5 || prog["/c/2"].Completed {
		t.Fatalf("expected lastPageRead=5 restored on /c/2, got %+v", prog["/c/2"])
	}
}
