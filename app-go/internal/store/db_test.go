package store

import (
	"path/filepath"
	"testing"

	"github.com/tszlznl/nanoyomi-mygo/internal/host"
)

func TestStoreLibraryProgressAndBackup(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(filepath.Join(dir, "library.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	inLib := true
	id, err := db.UpsertSeries(101, host.Manga{
		URL:   "/manga/lain",
		Title: "Serial Experiments",
	}, []host.Chapter{
		{URL: "/ch/1", Name: "Layer 01"},
		{URL: "/ch/2", Name: "Layer 02"},
	}, &inLib)
	if err != nil {
		t.Fatalf("UpsertSeries: %v", err)
	}

	if err := db.SaveProgress(id, "/ch/1", 18, true); err != nil {
		t.Fatalf("SaveProgress: %v", err)
	}

	lib, err := db.ListLibrary()
	if err != nil {
		t.Fatalf("ListLibrary: %v", err)
	}
	if len(lib) != 1 || lib[0].UnreadCount != 1 {
		t.Fatalf("unexpected library result: %+v", lib)
	}

	hist, err := db.ListHistory(10)
	if err != nil || len(hist) != 1 || hist[0].PageIndex != 18 {
		t.Fatalf("unexpected history: %+v err=%v", hist, err)
	}

	bakPath := filepath.Join(dir, "backup.db")
	if err := db.Backup(bakPath); err != nil {
		t.Fatalf("Backup: %v", err)
	}
}
