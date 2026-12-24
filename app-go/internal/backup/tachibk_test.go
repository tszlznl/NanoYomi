package backup

import (
	"path/filepath"
	"testing"

	"github.com/tszlznl/nanoyomi-mygo/internal/host"
	"github.com/tszlznl/nanoyomi-mygo/internal/store"
)

func TestTachibkRoundTrip(t *testing.T) {
	dir := t.TempDir()
	srcDB, err := store.Open(filepath.Join(dir, "src.db"))
	if err != nil {
		t.Fatalf("open src: %v", err)
	}
	defer srcDB.Close()

	inLib := true
	id, err := srcDB.UpsertSeries(42, host.Manga{
		URL:         "/series/cyberia",
		Title:       "Cyberia",
		Author:      "ABe",
		Description: "Wired manga",
		Genre:       []string{"Sci-Fi", "Psychological"},
	}, []host.Chapter{
		{URL: "/c/1", Name: "Ch 1", ChapterNumber: 1.0, Scanlator: "WiredGroup"},
		{URL: "/c/2", Name: "Ch 2", ChapterNumber: 2.5},
	}, &inLib)
	if err != nil {
		t.Fatalf("UpsertSeries: %v", err)
	}
	if err := srcDB.SaveProgress(id, "/c/1", 12, true); err != nil {
		t.Fatalf("SaveProgress: %v", err)
	}

	bakFile := filepath.Join(dir, "test.tachibk")
	if err := ExportTachibk(srcDB, bakFile); err != nil {
		t.Fatalf("ExportTachibk: %v", err)
	}

	dstDB, err := store.Open(filepath.Join(dir, "dst.db"))
	if err != nil {
		t.Fatalf("open dst: %v", err)
	}
	defer dstDB.Close()

	restored, err := ImportTachibk(dstDB, bakFile)
	if err != nil {
		t.Fatalf("ImportTachibk: %v", err)
	}
	if restored != 1 {
		t.Fatalf("expected 1 restored series, got %d", restored)
	}

	lib, err := dstDB.ListLibrary()
	if err != nil || len(lib) != 1 {
		t.Fatalf("ListLibrary: %+v err=%v", lib, err)
	}
	if lib[0].Title != "Cyberia" || len(lib[0].Chapters) != 2 || lib[0].UnreadCount != 1 {
		t.Fatalf("unexpected restored series: %+v", lib[0])
	}
}
