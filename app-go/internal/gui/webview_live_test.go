package gui

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestWebViewBridgeLive runs a real MyGo WebView window on the process's main goroutine via a helper binary
// (mygo.App.Run refuses to run on non-main goroutines, and go test runs tests on worker goroutines).
//
// Opt-in:
//
//	NANO_E2E_WEBVIEW=1 go test -run TestWebViewBridgeLive -v -timeout=120s ./internal/gui/
func TestWebViewBridgeLive(t *testing.T) {
	if os.Getenv("NANO_E2E_WEBVIEW") != "1" {
		t.Skip("set NANO_E2E_WEBVIEW=1 to run live MyGo WebView integration test")
	}

	root := findModuleRoot(t)

	// Write a temporary non-test runner in package gui (so it can call newWebViewBridge/preloadScriptForView),
	// and a tiny main package that invokes it on the real main goroutine. Both are removed on exit.
	tmpBridgeFile := filepath.Join(root, "internal", "gui", "zz_live_wv_e2e_tmp.go")
	if err := os.WriteFile(tmpBridgeFile, []byte(liveWVBridgeRunnerGo), 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(tmpBridgeFile)

	tmpDir, err := os.MkdirTemp(root, "tmp-wv-e2e-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)
	mainFile := filepath.Join(tmpDir, "main.go")
	if err := os.WriteFile(mainFile, []byte("package main\nimport \"github.com/tszlznl/nanoyomi-mygo/internal/gui\"\nfunc main() { gui.RunLiveWebViewBridgeE2EForTest() }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	relTmp, err := filepath.Rel(root, tmpDir)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/usr/bin/go", "run", "-race", "./"+relTmp)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "NANO_E2E_WV_CHILD=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("live WebView child failed: %v\n%s", err, out)
	}
	t.Logf("live WebView child passed:\n%s", out)
}

func findModuleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found from working directory")
		}
		dir = parent
	}
}

const liveWVBridgeRunnerGo = `package gui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

type liveWVFakeHost struct {
	mu     sync.Mutex
	events []map[string]any
	evName []string
}

func (h *liveWVFakeHost) SendWebViewEvent(event string, view int64, extra map[string]any) error {
	h.mu.Lock()
	h.events = append(h.events, extra)
	h.evName = append(h.evName, fmt.Sprintf("%s@%d", event, view))
	h.mu.Unlock()
	return nil
}
func (h *liveWVFakeHost) SetCookies(context.Context, string, []string) error { return nil }
func (h *liveWVFakeHost) SetUserAgent(context.Context, string, string) error  { return nil }

// RunLiveWebViewBridgeE2EForTest is invoked by the temporary helper main on the OS main goroutine.
func RunLiveWebViewBridgeE2EForTest() {
	if os.Getenv("NANO_E2E_WV_CHILD") != "1" {
		return
	}
	if err := runLiveWVBridgeScenario(); err != nil {
		fmt.Fprintln(os.Stderr, "LIVE WV E2E FAIL:", err)
		os.Exit(1)
	}
	fmt.Println("LIVE WV E2E PASS")
}

func runLiveWVBridgeScenario() error {
	fake := &liveWVFakeHost{}
	b := newWebViewBridge(fake)

	const viewID int64 = 4242
	b.mu.Lock()
	b.viewConfig[viewID] = &viewWebConfig{
		Interfaces: map[string]bool{"AndroidBridge": true},
		Listeners:  map[string]bool{"MsgPort": true},
		Scripts: []wvScript{
			{ID: 1, Script: "window.__scriptRan = (window.__scriptRan || 0) + 1;", Rules: []string{"*"}},
			{ID: 2, Script: "window.__wrongRuleRan = true;", Rules: []string{"https://nonmatching.invalid/*"}},
		},
	}
	b.mu.Unlock()

	bigPayload := strings.Repeat("子串🚀", 1200) // > 22 KB base64 -> >11 chunks
	const interceptBody = "intercepted-body-OK-中文"

	mux := http.NewServeMux()
	mux.HandleFunc("/main", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		rawBig, _ := json.Marshal(bigPayload)
		page := "<!doctype html><html><body>" +
			"<script>\n" +
			"window.__inlineOrderSnapshot = window.__scriptRan || 0;\n" +
			"window.__wrongRulePresent = !!window.__wrongRuleRan;\n" +
			"window.AndroidBridge.showToast('hello 世界', 42, true);\n" +
			"window.MsgPort.postMessage(" + string(rawBig) + ");\n" +
			"window.fetch('/api/pic.png', { method: 'GET' }).then(function(r) {\n" +
			"  return r.text().then(function(t) { window.__fetchResult = r.status + '|' + r.headers.get('x-custom') + '|' + t; });\n" +
			"}).catch(function(e) { window.__fetchResult = 'ERR:' + e; });\n" +
			"</script>\n" +
			"<iframe src=\"/frame\" style=\"width:100px;height:50px\"></iframe>" +
			"</body></html>"
		_, _ = w.Write([]byte(page))
	})
	mux.HandleFunc("/frame", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<!doctype html><html><body><script>\n" +
			"if (window.MsgPort) window.MsgPort.postMessage('iframe-direct-msg');\n" +
			"if (window.AndroidBridge) window.AndroidBridge.fromFrame('iframe-called');\n" +
			"</script></body></html>"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	doneCh := make(chan error, 1)
	mygo.App.WhenReady(func() {
		w := mygo.NewWindow(mygo.WindowOptions{
			Title:  "wv-live-test",
			Width:  640,
			Height: 480,
			URL:    "about:blank",
			Hidden: true,
			Page: mygo.PageOptions{
				PreloadScript:    preloadScriptForView(viewID),
				PreloadAllFrames: true,
			},
		})
		b.bindPageEvents(viewID, w.Page())
		b.mu.Lock()
		b.windows[viewID] = w
		b.mu.Unlock()

		stopIntercept := make(chan struct{})
		go func() {
			seen := map[string]bool{}
			ticker := time.NewTicker(25 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stopIntercept:
					return
				case <-ticker.C:
					fake.mu.Lock()
					for i, ev := range fake.events {
						if fake.evName[i] != "request@"+fmt.Sprint(viewID) {
							continue
						}
						id, _ := ev["id"].(string)
						if id == "" || seen[id] {
							continue
						}
						seen[id] = true
						ansJSON, _ := json.Marshal(map[string]any{
							"status":  201,
							"reason":  "Created",
							"headers": map[string]string{"X-Custom": "yes"},
							"body":    base64.StdEncoding.EncodeToString([]byte(interceptBody)),
						})
						script := fmt.Sprintf("(function(w){ w.__yomiIntercepted(%s, %s); })(window)", mustJSONStr(id), string(ansJSON))
						go func(code string) { _, _ = w.Page().Eval(code) }(script)
					}
					fake.mu.Unlock()
				}
			}
		}()

		_ = w.Page().LoadURL(srv.URL + "/main")

		go func() {
			finish := func(err error) {
				close(stopIntercept)
				doneCh <- err
				mygo.App.Quit()
			}
			deadline := time.Now().Add(30 * time.Second)
			for time.Now().Before(deadline) {
				toastOK, bigMsgOK, iframeCallOK, iframeMsgOK := false, false, false, false
				fake.mu.Lock()
				for i, e := range fake.events {
					name := fake.evName[i]
					if name == "call@"+fmt.Sprint(viewID) {
						method, _ := e["method"].(string)
						if e["name"] == "AndroidBridge" && method == "showToast" {
							if args, ok := e["args"].(json.RawMessage); ok {
								var arr []any
								if json.Unmarshal(args, &arr) == nil && len(arr) == 3 && arr[0] == "hello 世界" {
									toastOK = true
								}
							}
						}
						if e["name"] == "AndroidBridge" && method == "fromFrame" {
							iframeCallOK = true
						}
					}
					if name == "message@"+fmt.Sprint(viewID) {
						data, _ := e["data"].(string)
						if data == bigPayload {
							bigMsgOK = true
						}
						if data == "iframe-direct-msg" {
							iframeMsgOK = true
						}
					}
				}
				fake.mu.Unlock()

				if toastOK && bigMsgOK && iframeCallOK && iframeMsgOK {
					time.Sleep(300 * time.Millisecond)
					type evalOut struct {
						v   any
						err error
					}
					ch := make(chan evalOut, 1)
					go func() {
						v, err := w.Page().Eval("JSON.stringify({order: window.__inlineOrderSnapshot || 0, wrong: !!window.__wrongRulePresent, fetchRes: window.__fetchResult || ''})")
						ch <- evalOut{v, err}
					}()
					var er evalOut
					select {
					case er = <-ch:
					case <-time.After(10 * time.Second):
						finish(fmt.Errorf("Eval timed out"))
						return
					}
					if er.err != nil {
						finish(fmt.Errorf("page Eval failed: %w", er.err))
						return
					}
					s, _ := er.v.(string)
					var m map[string]any
					_ = json.Unmarshal([]byte(s), &m)
					order, _ := m["order"].(float64)
					wrong, _ := m["wrong"].(bool)
					fetchRes, _ := m["fetchRes"].(string)
					if int(order) != 1 {
						finish(fmt.Errorf("addScript order expected 1, got %v (raw=%v)", order, er.v))
						return
					}
					if wrong {
						finish(fmt.Errorf("non-matching addScript rule executed"))
						return
					}
					if fetchRes != "201|yes|"+interceptBody {
						finish(fmt.Errorf("fetch intercept expected %q, got %q", "201|yes|"+interceptBody, fetchRes))
						return
					}
					finish(nil)
					return
				}
				time.Sleep(80 * time.Millisecond)
			}
			fake.mu.Lock()
			names := append([]string(nil), fake.evName...)
			fake.mu.Unlock()
			finish(fmt.Errorf("timed out waiting for bridge events; events=%v", names))
		}()
	})

	runErr := mygo.App.Run()
	err := <-doneCh
	if err != nil {
		return err
	}
	return runErr
}

func mustJSONStr(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
`
