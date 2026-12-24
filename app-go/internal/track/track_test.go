package track

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAniListSearchAndUpdate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"Page":{"media":[{"id":30001,"chapters":45,"status":"FINISHED","title":{"romaji":"Blame!"}}]}}}`))
	}))
	defer srv.Close()

	c := NewAniListClient("tok-123")
	c.Endpoint = srv.URL

	res, err := c.Search(context.Background(), "Blame")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(res) != 1 || res[0].RemoteID != 30001 || res[0].Title != "Blame!" {
		t.Fatalf("unexpected search results: %+v", res)
	}

	if err := c.UpdateProgress(context.Background(), 30001, 10, 9.0); err != nil {
		t.Fatalf("UpdateProgress: %v", err)
	}
}
