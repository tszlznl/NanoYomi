package sync

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	"github.com/tszlznl/nanoyomi-mygo/internal/host"
	"github.com/tszlznl/nanoyomi-mygo/internal/store"
)

func TestSyncYomiPushAndPull(t *testing.T) {
	var mu sync.Mutex
	var stored []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Token") != "secret-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/sync/content" {
			http.Error(w, "wrong path "+r.URL.Path, http.StatusNotFound)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			if r.Header.Get("Content-Encoding") != "gzip" {
				http.Error(w, "expected Content-Encoding gzip", http.StatusBadRequest)
				return
			}
			stored, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = w.Write(stored)
		default:
			http.Error(w, "unsupported method "+r.Method, http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	db1, err := store.Open(filepath.Join(dir, "db1.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db1.Close()

	inLib := true
	if _, err := db1.UpsertSeries(7, host.Manga{URL: "/m/1", Title: "SyncTest", Genre: host.GenreList{"动作", "奇幻"}}, []host.Chapter{{URL: "/c/1", Name: "Ep 1"}}, &inLib); err != nil {
		t.Fatal(err)
	}

	client := NewClient(srv.URL, "secret-key")
	if err := client.Push(context.Background(), db1); err != nil {
		t.Fatalf("Push: %v", err)
	}

	db2, err := store.Open(filepath.Join(dir, "db2.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()

	n, err := client.Pull(context.Background(), db2)
	if err != nil {
		t.Fatalf("Pull: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1 pulled series, got %d", n)
	}
}
