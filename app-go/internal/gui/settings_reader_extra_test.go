package gui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/tszlznl/nanoyomi-mygo/internal/host"
)

func TestExtensionSourceDedupAndUninstall(t *testing.T) {
	a := &App{}
	merged := a.mergeExtensionSources("pkg.a", []host.SourceInfo{{ID: 1, Name: "S1"}, {ID: 2, Name: "S2"}})
	if len(merged) != 2 {
		t.Fatalf("expected 2 sources, got %d", len(merged))
	}
	// Reinstalling same extension must replace rather than append.
	merged = a.mergeExtensionSources("pkg.a", []host.SourceInfo{{ID: 1, Name: "S1-updated"}})
	if len(merged) != 1 || merged[0].Name != "S1-updated" {
		t.Fatalf("expected replaced single source, got %+v", merged)
	}
	// Overlapping source ID across extensions must deduplicate.
	merged = a.mergeExtensionSources("pkg.b", []host.SourceInfo{{ID: 1, Name: "S1-dup"}, {ID: 3, Name: "S3"}})
	if len(merged) != 2 {
		t.Fatalf("expected deduplicated 2 sources across packages, got %+v", merged)
	}
	merged = a.removeExtensionSources("pkg.b")
	if len(merged) != 1 || merged[0].Name != "S1-updated" {
		t.Fatalf("expected remaining pkg.a source after uninstall pkg.b, got %+v", merged)
	}
	if !sourceInList(merged, 1) || sourceInList(merged, 3) {
		t.Fatalf("unexpected sourceInList results")
	}
}

func TestPathInsideDir(t *testing.T) {
	base := t.TempDir()
	inside := filepath.Join(base, "ext.jar")
	outside := filepath.Join(filepath.Dir(base), "ext.jar")
	if !pathInsideDir(base, inside) {
		t.Fatalf("expected %s inside %s", inside, base)
	}
	if pathInsideDir(base, outside) || pathInsideDir(base, base) {
		t.Fatalf("expected outside or root itself not treated as child jar")
	}
}

func TestAdjacentChapterSkipsHiddenScanlators(t *testing.T) {
	// Newest-first order (matches rec.Chapters): v2, v1(hidden group B), v0(group A).
	chs := []host.Chapter{
		{URL: "v2", Name: "2", Scanlator: "groupB"},
		{URL: "v1", Name: "1", Scanlator: "B"},
		{URL: "v0", Name: "0", Scanlator: "groupA"},
	}
	hidden := map[string]bool{"B": true}
	// prevPage (older chapter, delta +1) from v2 must skip hidden v1 and land on v0.
	ch, ok := adjacentChapter(chs, "v2", 1, hidden)
	if !ok || ch.URL != "v0" {
		t.Fatalf("expected adjacent older visible chapter v0, got %+v ok=%v", ch, ok)
	}
	// Boundary when at oldest visible chapter.
	if _, ok := adjacentChapter(chs, "v0", 1, hidden); ok {
		t.Fatalf("expected boundary at oldest visible chapter")
	}
	// nextPage (newer chapter, delta -1) from v0 -> v2 (skipping hidden v1).
	ch, ok = adjacentChapter(chs, "v0", -1, hidden)
	if !ok || ch.URL != "v2" {
		t.Fatalf("expected newer visible chapter v2 skipping hidden, got %+v ok=%v", ch, ok)
	}
}

type fakeWebViewHost struct {
	mu     sync.Mutex
	events []recordedWVEvent
}

type recordedWVEvent struct {
	event string
	view  int64
	extra map[string]any
}

func (f *fakeWebViewHost) SendWebViewEvent(event string, view int64, extra map[string]any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, recordedWVEvent{event: event, view: view, extra: extra})
	return nil
}

func (f *fakeWebViewHost) SetCookies(context.Context, string, []string) error { return nil }
func (f *fakeWebViewHost) SetUserAgent(context.Context, string, string) error { return nil }

func (f *fakeWebViewHost) byEvent(name string) []recordedWVEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []recordedWVEvent
	for _, e := range f.events {
		if e.event == name {
			out = append(out, e)
		}
	}
	return out
}

func formatTestBridgeLines(viewID int, payload any) []string {
	raw, _ := json.Marshal(payload)
	b64 := base64.StdEncoding.EncodeToString(raw)
	parts := max(1, (len(b64)+bridgeChunkSize-1)/bridgeChunkSize)
	lines := make([]string, 0, parts)
	for p := range parts {
		end := min((p+1)*bridgeChunkSize, len(b64))
		lines = append(lines, fmt.Sprintf("%sT1-%d:%d/%d:%s", bridgeConsolePrefix, viewID, p+1, parts, b64[p*bridgeChunkSize:end]))
	}
	return lines
}

func TestWebViewBridgeChunkReassemblyOutOfOrderAndEvents(t *testing.T) {
	fake := &fakeWebViewHost{}
	b := newWebViewBridge(fake)
	viewID := int64(55)

	longText := strings.Repeat("中文与🌟混合payload-abcde", 300) // > 7 KB JSON, spans > 4 base64 chunks
	lines := formatTestBridgeLines(int(viewID), map[string]any{
		"t": "call", "name": "AndroidBridge", "method": "showText", "args": []any{longText, 42, true},
	})
	if len(lines) < 4 {
		t.Fatalf("expected multi-chunk test payload, got %d chunks", len(lines))
	}
	// Deliver every chunk in reverse order (out-of-order transport must still reassemble once all parts arrive).
	for idx := len(lines) - 1; idx >= 0; idx-- {
		if !b.handleConsoleText(viewID, lines[idx]) {
			t.Fatalf("bridge line should be consumed")
		}
	}
	if b.handleConsoleText(viewID, "normal page console message") {
		t.Fatalf("ordinary console line must not be swallowed as bridge transport")
	}

	calls := fake.byEvent("call")
	if len(calls) != 1 || calls[0].view != viewID {
		t.Fatalf("expected exactly 1 reassembled call event, got %+v", calls)
	}
	if calls[0].extra["name"] != "AndroidBridge" || calls[0].extra["method"] != "showText" {
		t.Fatalf("unexpected call metadata: %+v", calls[0].extra)
	}
	var args []any
	rawArgs, ok := calls[0].extra["args"].(json.RawMessage)
	if !ok || json.Unmarshal(rawArgs, &args) != nil || len(args) != 3 {
		t.Fatalf("expected args forwarded as JSON array, got %T %v", calls[0].extra["args"], calls[0].extra["args"])
	}
	if args[0] != longText {
		t.Fatalf("reassembled unicode argument mismatch")
	}

	// message and request payloads (single chunk).
	b.handleConsoleText(viewID, formatTestBridgeLines(int(viewID), map[string]any{
		"t": "message", "name": "Port", "data": `{"hi":1}`, "origin": "https://example.com", "main": true,
	})[0])
	b.handleConsoleText(viewID, formatTestBridgeLines(int(viewID), map[string]any{
		"t": "request", "id": "req-1", "url": "https://example.com/a", "method": "POST", "main": false,
	})[0])

	msgs := fake.byEvent("message")
	if len(msgs) != 1 || msgs[0].extra["data"] != `{"hi":1}` || msgs[0].extra["origin"] != "https://example.com" || msgs[0].extra["main"] != true {
		t.Fatalf("unexpected message event: %+v", msgs)
	}
	reqs := fake.byEvent("request")
	if len(reqs) != 1 || reqs[0].extra["id"] != "req-1" || reqs[0].extra["method"] != "POST" {
		t.Fatalf("unexpected request event: %+v", reqs)
	}
}

func TestServeBridgeConfigAndOptionsPreflight(t *testing.T) {
	b := newWebViewBridge(&fakeWebViewHost{})
	viewID := int64(99)
	b.viewConfig[viewID] = &viewWebConfig{
		Interfaces: map[string]bool{"Zeta": true, "Alpha": true},
		Listeners:  map[string]bool{"Port": true},
		Scripts: []wvScript{
			{ID: 1, Script: "1", Rules: []string{"https://example.com/*"}},
			{ID: 2, Script: "2", Rules: nil},
		},
	}

	req := httptest.NewRequest(http.MethodGet, bridgeConfigScheme+"://config/"+fmt.Sprint(viewID), nil)
	rec := httptest.NewRecorder()
	b.serveBridgeConfig(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("unexpected status %d or CORS header %v", rec.Code, rec.Header())
	}
	var body struct {
		Interfaces []string   `json:"interfaces"`
		Listeners  []string   `json:"listeners"`
		Scripts    []wvScript `json:"scripts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Interfaces) != 2 || body.Interfaces[0] != "Alpha" || len(body.Listeners) != 1 || len(body.Scripts) != 2 {
		t.Fatalf("unexpected bridge config body: %+v", body)
	}

	// Empty view returns empty arrays (not null) so JS `cfg.interfaces.length` never fails.
	rec2 := httptest.NewRecorder()
	b.serveBridgeConfig(rec2, httptest.NewRequest(http.MethodGet, bridgeConfigScheme+"://config/12345", nil))
	if !strings.Contains(rec2.Body.String(), `"interfaces":[]`) {
		t.Fatalf("expected empty array JSON for unknown view, got %s", rec2.Body.String())
	}
}

func TestPreloadScriptForViewHasNoTemplatePlaceholdersLeft(t *testing.T) {
	js := preloadScriptForView(1234)
	if strings.Contains(js, "__VIEW_ID__") || !strings.Contains(js, "var VIEW = 1234;") {
		t.Fatalf("preload script view ID not substituted correctly")
	}
}

func TestTouchScriptAndFields(t *testing.T) {
	js := touchScript(1, 12.5, 34)
	for _, want := range []string{"elementFromPoint", "click", "touchend", "12.500000, y = 34.000000"} {
		if !strings.Contains(js, want) {
			t.Fatalf("touchScript missing %q:\n%s", want, js)
		}
	}
	raw := json.RawMessage(`{"width":640,"height":480,"x":10.5}`)
	if w, h := intField(raw, "width"), intField(raw, "height"); w != 640 || h != 480 {
		t.Fatalf("unexpected width/height: %d,%d", w, h)
	}
	if got := floatField(raw, "x"); got != 10.5 {
		t.Fatalf("unexpected float x: %v", got)
	}
}
