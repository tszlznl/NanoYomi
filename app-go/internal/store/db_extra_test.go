package store

import (
	"path/filepath"
	"testing"

	"github.com/tszlznl/nanoyomi-mygo/internal/host"
)

func TestGetSeriesIncludesNonLibraryAndDeleteExtension(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	inLib := false
	id, err := db.UpsertSeries(42, host.Manga{URL: "/m/1", Title: "非书库漫画"}, []host.Chapter{
		{URL: "/c/2", Name: "2", ChapterNumber: 2},
		{URL: "/c/1", Name: "1", ChapterNumber: 1},
	}, &inLib)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveProgress(id, "/c/1", 3, true); err != nil {
		t.Fatal(err)
	}

	// Non-library series must not appear in ListLibrary, but must be retrievable via GetSeries (history entry).
	lib, err := db.ListLibrary()
	if err != nil {
		t.Fatal(err)
	}
	if len(lib) != 0 {
		t.Fatalf("expected non-library series absent from ListLibrary, got %d", len(lib))
	}

	rec, err := db.GetSeries(id)
	if err != nil {
		t.Fatalf("GetSeries for non-library entry failed: %v", err)
	}
	if rec.Title != "非书库漫画" || rec.InLibrary || rec.UnreadCount != 1 || len(rec.Chapters) != 2 {
		t.Fatalf("unexpected GetSeries result: %+v", rec)
	}

	if err := db.SaveExtension(ExtensionRecord{Package: "pkg.a", Name: "A", Version: "1.0", JarPath: "/tmp/a.jar", SigningKey: "k1"}); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteExtension("pkg.a"); err != nil {
		t.Fatal(err)
	}
	exts, err := db.ListExtensions()
	if err != nil || len(exts) != 0 {
		t.Fatalf("expected empty extensions after DeleteExtension, got %+v err=%v", exts, err)
	}

	// Deleting an extension must not delete library series.
	stillThere, err := db.GetSeries(id)
	if err != nil || stillThere.ID != id {
		t.Fatalf("series lost after DeleteExtension: %+v err=%v", stillThere, err)
	}
}
