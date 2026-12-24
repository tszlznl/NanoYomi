package host

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestClientNDJSONProtocol(t *testing.T) {
	dir := t.TempDir()
	mockHost := filepath.Join(dir, "mock-host.sh")
	// Mirrors Main.kt responses: inspect -> {key,pkg,...}, load -> source ids as strings,
	// genre as string, download progress echoed as JSON number matching request's progress token.
	script := `#!/bin/sh
while IFS= read -r line; do
  rid=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  case "$line" in
    *'"op":"inspect"'*)
      printf '{"id":%s,"result":{"pkg":"eu.kanade.test","name":"TestExt","version":"1.0","key":"abc123"}}\n' "$rid"
      ;;
    *'"op":"popular"'*)
      printf '{"id":%s,"error":"CloudflareChallengeException: blocked","challenge":{"url":"https://example.com","userAgent":"Mozilla/5.0"}}\n' "$rid"
      ;;
    *'"op":"load"'*)
      printf '{"id":%s,"result":[{"id":"123456789","name":"Src","lang":"ja","supportsLatest":true,"baseUrl":"https://example.com"}]}\n' "$rid"
      ;;
    *'"op":"download"'*)
      tok=$(printf '%s' "$line" | sed -n 's/.*"progress":\([0-9]*\).*/\1/p')
      printf '{"progress":%s,"pct":50}\n' "$tok"
      printf '{"progress":%s,"pct":100}\n' "$tok"
      printf '{"id":%s,"result":"/tmp/page.bin"}\n' "$rid"
      ;;
    *'"op":"setCookies"'*)
      printf '{"id":%s,"result":true}\n' "$rid"
      ;;
  esac
done
`
	if err := os.WriteFile(mockHost, []byte(script), 0o755); err != nil {
		t.Fatalf("write mock host: %v", err)
	}

	client, err := Start(mockHost, dir)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer client.Close()

	info, err := client.Inspect(context.Background(), "/tmp/test.jar")
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if info.Package != "eu.kanade.test" || info.SigningKey != "abc123" {
		t.Fatalf("unexpected InspectResult: %+v", info)
	}

	_, err = client.Popular(context.Background(), 1, 1)
	var cfErr *CloudflareChallengeError
	if !errors.As(err, &cfErr) {
		t.Fatalf("expected CloudflareChallengeError, got %v", err)
	}
	if cfErr.Challenge.URL != "https://example.com" {
		t.Fatalf("unexpected challenge url: %+v", cfErr.Challenge)
	}

	sources, err := client.Load(context.Background(), "/tmp/test.jar", "abc123")
	if err != nil || len(sources) != 1 || sources[0].ID != 123456789 {
		t.Fatalf("expected string source id to decode into int64: %+v err=%v", sources, err)
	}

	pcts := make(chan int, 4)
	_, err = client.Download(context.Background(), 123456789, nil, "https://example.com/p.jpg", func(pct int) {
		pcts <- pct
	})
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	close(pcts)
	var got []int
	for p := range pcts {
		got = append(got, p)
	}
	if len(got) != 2 || got[0] != 50 || got[1] != 100 {
		t.Fatalf("expected progress callbacks [50 100] from numeric token, got %v", got)
	}

	if err := client.SetCookies(context.Background(), "https://example.com", []string{"cf_clearance=xyz; Path=/; Secure"}); err != nil {
		t.Fatalf("SetCookies: %v", err)
	}
}

func TestGenreListJSONRoundTrip(t *testing.T) {
	m := Manga{URL: "/m", Title: "T", Genre: GenreList{"Sci-Fi", "Psychological"}}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if raw["genre"] != "Sci-Fi, Psychological" {
		t.Fatalf("expected host string genre on wire, got %v", raw["genre"])
	}

	var decoded Manga
	if err := json.Unmarshal([]byte(`{"url":"/m","title":"T","genre":"动作, 奇幻, "}`), &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Genre) != 2 || decoded.Genre[0] != "动作" || decoded.Genre[1] != "奇幻" {
		t.Fatalf("unexpected decoded genre list: %#v", decoded.Genre)
	}
}
