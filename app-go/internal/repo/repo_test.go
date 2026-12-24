package repo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestFetchIndexAndDownload(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.min.json":
			_, _ = w.Write([]byte(`[{"name":"DemoSource","pkg":"eu.kanade.demo","apk":"demo.apk","lang":"en","code":1,"version":"1.2.3","nsfw":0}]`))
		case "/apk/demo.apk":
			_, _ = w.Write([]byte("PK-mock-apk"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	indexURL := srv.URL + "/index.min.json"
	entries, err := FetchIndex(context.Background(), indexURL)
	if err != nil {
		t.Fatalf("FetchIndex: %v", err)
	}
	if len(entries) != 1 || entries[0].Pkg != "eu.kanade.demo" {
		t.Fatalf("unexpected entries: %+v", entries)
	}

	dst, err := DownloadExtension(context.Background(), indexURL, entries[0].APK, t.TempDir())
	if err != nil {
		t.Fatalf("DownloadExtension: %v", err)
	}
	data, err := os.ReadFile(dst)
	if err != nil || string(data) != "PK-mock-apk" {
		t.Fatalf("unexpected downloaded bytes: %q err=%v", string(data), err)
	}
}
