package gui

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestWebViewFullBridgeLive exercises the real JVM host WebView/WebViews glue
// against the real MyGo WebViewBridge in a live WebKit window.
// Opt-in: NANO_E2E_WEBVIEW=1 go test -run TestWebViewFullBridgeLive -v -timeout=180s ./internal/gui/
func TestWebViewFullBridgeLive(t *testing.T) {
	if os.Getenv("NANO_E2E_WEBVIEW") != "1" {
		t.Skip("set NANO_E2E_WEBVIEW=1 to run live WebView integration tests")
	}
	root := findModuleRoot(t)
	hostLib := os.Getenv("NANO_WV_HOST_LIB")
	if hostLib == "" {
		hostLib = filepath.Join(filepath.Dir(root), "host", "build", "install", "yomi-host", "lib")
	}
	if st, err := os.Stat(filepath.Join(hostLib, "yomi-host.jar")); err != nil || st.IsDir() {
		t.Skipf("built JVM host libs not found at %s (run ./gradlew installDist first)", hostLib)
	}

	javacBin := findJavaTool("javac")
	javaBin := findJavaTool("java")
	if javacBin == "" || javaBin == "" {
		t.Skip("javac/java not found")
	}

	tmpBridgeFile := filepath.Join(root, "internal", "gui", "zz_live_wv_full_tmp.go")
	if err := os.WriteFile(tmpBridgeFile, []byte(liveWVFullBridgeRunnerGo), 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(tmpBridgeFile)

	tmpDir, err := os.MkdirTemp(root, "tmp-wv-full-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)
	mainFile := filepath.Join(tmpDir, "main.go")
	if err := os.WriteFile(mainFile, []byte("package main\nimport \"github.com/tszlznl/nanoyomi-mygo/internal/gui\"\nfunc main() { gui.RunLiveFullWebViewBridgeForTest() }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	relTmp, err := filepath.Rel(root, tmpDir)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/go", "run", "-race", "./"+relTmp)
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"NANO_E2E_WEBVIEW_FULL_CHILD=1",
		"NANO_WV_HOST_LIB="+hostLib,
		"NANO_WV_JAVA="+javaBin,
		"NANO_WV_JAVAC="+javacBin,
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return cmd.Process.Kill()
	}
	var out bytes.Buffer
	liveLogPath := filepath.Join(os.TempDir(), "nanoyomi-full-wv-child.log")
	if lf, ferr := os.Create(liveLogPath); ferr == nil {
		defer lf.Close()
		mw := io.MultiWriter(&out, lf)
		cmd.Stdout = mw
		cmd.Stderr = mw
	} else {
		cmd.Stdout = &out
		cmd.Stderr = &out
	}
	err = cmd.Run()
	if err != nil {
		t.Fatalf("live full WebView child failed: %v (live log also at %s)\n%s", err, liveLogPath, out.String())
	}
	t.Logf("live full WebView child passed:\n%s", out.String())
}

func findJavaTool(name string) string {
	candidates := []string{}
	if jh := os.Getenv("JAVA_HOME"); jh != "" {
		candidates = append(candidates, filepath.Join(jh, "bin", name))
	}
	candidates = append(candidates,
		"/usr/lib/noir/lib/runtime/bin/"+name,
		"/usr/lib/jvm/default/bin/"+name,
	)
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	p, _ := exec.LookPath(name)
	return p
}

const liveWVFullBridgeRunnerGo = `package gui

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/tszlznl/nanoyomi-mygo/internal/host"
)

type pipeWVHost struct {
	mu  sync.Mutex
	in  io.WriteCloser
	kv  map[string]string
	sq  map[string]uint64
	evs map[string]uint64
}

func (p *pipeWVHost) writeJSON(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if os.Getenv("NANO_WV_TRACE") == "1" {
		s := string(b)
		if len(s) > 240 {
			s = s[:240] + "..."
		}
		fmt.Fprintln(os.Stderr, "[go->java]", s)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, err = p.in.Write(append(b, '\n'))
	return err
}

func (p *pipeWVHost) SendWebViewEvent(event string, view int64, extra map[string]any) error {
	m := make(map[string]any, len(extra)+2)
	for k, v := range extra {
		m[k] = v
	}
	m["wvEvent"] = event
	m["view"] = view
	return p.writeJSON(m)
}

func (p *pipeWVHost) SetCookies(context.Context, string, []string) error { return nil }
func (p *pipeWVHost) SetUserAgent(context.Context, string, string) error  { return nil }

func (p *pipeWVHost) recordKV(key, val string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.kv[key] = val
	p.sq[key]++
}

func (p *pipeWVHost) recordEvent(name string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.evs[name]++
}

func (p *pipeWVHost) getKV(key string) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	v, ok := p.kv[key]
	return v, ok
}

func (p *pipeWVHost) eval(key, js string, timeout time.Duration, pred func(string) bool) (string, error) {
	fullKey := "eval:" + key
	p.mu.Lock()
	before := p.sq[fullKey]
	p.mu.Unlock()
	if err := p.writeJSON(map[string]any{"cmd": "eval", "key": key, "js": js}); err != nil {
		return "", err
	}
	deadline := time.Now().Add(timeout)
	lastSend := time.Now()
	for time.Now().Before(deadline) {
		p.mu.Lock()
		v, ok := p.kv[fullKey]
		fresh := p.sq[fullKey] > before
		p.mu.Unlock()
		if ok && fresh && pred(v) {
			return v, nil
		}
		time.Sleep(150 * time.Millisecond)
		if time.Since(lastSend) >= 250*time.Millisecond && time.Until(deadline) > 500*time.Millisecond {
			_ = p.writeJSON(map[string]any{"cmd": "eval", "key": key, "js": js})
			lastSend = time.Now()
		}
	}
	last, _ := p.getKV(fullKey)
	return last, fmt.Errorf("timeout waiting for eval %s (last value=%q)", fullKey, last)
}

func isTruthyStr(s string) bool { return strings.TrimSpace(s) == "true" }

func RunLiveFullWebViewBridgeForTest() {
	if os.Getenv("NANO_E2E_WEBVIEW_FULL_CHILD") != "1" {
		return
	}
	doneCh := make(chan error, 1)
	go func() {
		err := runLiveFullWVScenario()
		if err != nil {
			mygo.App.Quit()
		}
		doneCh <- err
	}()
	go func() {
		select {
		case err := <-doneCh:
			if err != nil {
				fmt.Fprintln(os.Stderr, "LIVE FULL WV FAIL:", err)
				os.Exit(1)
			}
		case <-time.After(100 * time.Second):
			fmt.Fprintln(os.Stderr, "LIVE FULL WV FAIL: overall scenario hard timeout")
			os.Exit(2)
		}
	}()
	runErr := mygo.App.Run()
	select {
	case err := <-doneCh:
		if err != nil || runErr != nil {
			fmt.Fprintln(os.Stderr, "LIVE FULL WV FAIL:", err, "runErr:", runErr)
			os.Exit(1)
		}
	default:
	}
	if runErr != nil {
		fmt.Fprintln(os.Stderr, "LIVE FULL WV FAIL: runErr:", runErr)
		os.Exit(1)
	}
	fmt.Println("LIVE FULL WV PASS")
}

func runLiveFullWVScenario() (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("scenario panic: %v\n%s", r, debug.Stack())
		}
	}()
	stepLog := func(format string, args ...any) {
		fmt.Fprintf(os.Stderr, "[wv-full-step %s] "+format+"\n", append([]any{time.Now().Format("15:04:05.000")}, args...)...)
	}
	stepLog("scenario starting")
	hostLib := os.Getenv("NANO_WV_HOST_LIB")
	javaBin := os.Getenv("NANO_WV_JAVA")
	javacBin := os.Getenv("NANO_WV_JAVAC")

	work, err := os.MkdirTemp("", "wv-full-java-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	javaSrc := filepath.Join(work, "WvProbeHarness.java")
	if err := os.WriteFile(javaSrc, []byte(wvProbeHarnessJava), 0o644); err != nil {
		return err
	}
	classesDir := filepath.Join(work, "classes")
	_ = os.MkdirAll(classesDir, 0o755)
	stepLog("compiling Java harness with %s into %s (hostLib=%s)", javacBin, classesDir, hostLib)
	javac := exec.Command(javacBin, "--release", "17", "-encoding", "UTF-8", "-cp", hostLib+"/*", "-d", classesDir, javaSrc)
	if out, err := javac.CombinedOutput(); err != nil {
		return fmt.Errorf("javac failed: %w\n%s", err, out)
	}
	stepLog("javac succeeded")

	var mu sync.Mutex
	netHits := map[string]int{}
	recordHit := func(p string) {
		mu.Lock()
		netHits[p]++
		mu.Unlock()
	}
	hitsOf := func(p string) int {
		mu.Lock()
		defer mu.Unlock()
		return netHits[p]
	}
	mainHdrs := map[int]http.Header{}
	mainSeq := 0

	pixelPNG, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
	if err != nil {
		return err
	}

	mux := http.NewServeMux()
	var baseURL string
	mux.HandleFunc("/main", func(w http.ResponseWriter, r *http.Request) {
		recordHit("/main")
		mu.Lock()
		mainSeq++
		mainHdrs[mainSeq] = r.Header.Clone()
		mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, fullWVMainHTML)
	})
	mux.HandleFunc("/frame", func(w http.ResponseWriter, r *http.Request) {
		recordHit("/frame")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		target, _ := json.Marshal(baseURL + "/api/frame-fetch")
		fmt.Fprintf(w, "<!doctype html><html><body><script>fetch(%s).then(function(r){return r.text().then(function(t){window.top.postMessage({__iframeFetch: r.status+'|'+t},'*');});}).catch(function(e){window.top.postMessage({__iframeFetch:'ERR:'+e},'*');});</script></body></html>", target)
	})
	mux.HandleFunc("/api/fetch-intercept", func(w http.ResponseWriter, r *http.Request) {
		recordHit("/api/fetch-intercept")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprint(w, "NETWORK-SHOULD-NOT-BE-USED")
	})
	mux.HandleFunc("/api/fetch-pass", func(w http.ResponseWriter, r *http.Request) {
		recordHit("/api/fetch-pass")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("X-Net", "net-fetch")
		w.WriteHeader(202)
		fmt.Fprint(w, "network-fetch-ok")
	})
	mux.HandleFunc("/api/xhr-intercept", func(w http.ResponseWriter, r *http.Request) {
		recordHit("/api/xhr-intercept")
		fmt.Fprint(w, "NETWORK-SHOULD-NOT-BE-USED")
	})
	mux.HandleFunc("/api/xhr-pass", func(w http.ResponseWriter, r *http.Request) {
		recordHit("/api/xhr-pass")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("X-Net", "net-xhr")
		fmt.Fprint(w, "network-xhr-ok")
	})
	mux.HandleFunc("/js/script-intercept.js", func(w http.ResponseWriter, r *http.Request) {
		recordHit("/js/script-intercept.js")
		fmt.Fprint(w, "window.__p.scriptNet = 'WRONG';")
	})
	mux.HandleFunc("/js/script-setattr.js", func(w http.ResponseWriter, r *http.Request) {
		recordHit("/js/script-setattr.js")
		fmt.Fprint(w, "window.__p.scriptSetattrNet = 'WRONG';")
	})
	mux.HandleFunc("/js/script-pass.js", func(w http.ResponseWriter, r *http.Request) {
		recordHit("/js/script-pass.js")
		w.Header().Set("Content-Type", "application/javascript")
		fmt.Fprint(w, "window.__p.scriptPass = 'script-passed-ok';")
	})
	mux.HandleFunc("/img/pixel-i.png", func(w http.ResponseWriter, r *http.Request) {
		recordHit("/img/pixel-i.png")
		w.Header().Set("Content-Type", "image/png")
		w.Write(pixelPNG)
	})
	mux.HandleFunc("/img/pixel-p.png", func(w http.ResponseWriter, r *http.Request) {
		recordHit("/img/pixel-p.png")
		w.Header().Set("Content-Type", "image/png")
		w.Write(pixelPNG)
	})
	mux.HandleFunc("/css/css-i.css", func(w http.ResponseWriter, r *http.Request) {
		recordHit("/css/css-i.css")
		fmt.Fprint(w, ".probe-css { color: rgb(99, 99, 99); }")
	})
	mux.HandleFunc("/api/frame-fetch", func(w http.ResponseWriter, r *http.Request) {
		recordHit("/api/frame-fetch")
		fmt.Fprint(w, "NETWORK-SHOULD-NOT-BE-USED")
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()
	baseURL = srv.URL

	jcmd := exec.Command(javaBin, "-cp", classesDir+string(os.PathListSeparator)+hostLib+"/*", "WvProbeHarness", work+"/data", baseURL)
	stdin, err := jcmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := jcmd.StdoutPipe()
	if err != nil {
		return err
	}
	jcmd.Stderr = os.Stderr
	if err := jcmd.Start(); err != nil {
		return err
	}
	procExitCh := make(chan error, 1)
	go func() { procExitCh <- jcmd.Wait() }()
	defer func() {
		_ = stdin.Close()
		select {
		case <-procExitCh:
		default:
			_ = jcmd.Process.Kill()
			<-procExitCh
		}
	}()

	ph := &pipeWVHost{in: stdin, kv: map[string]string{}, sq: map[string]uint64{}, evs: map[string]uint64{}}
	b := newWebViewBridge(ph)

	readyCh := make(chan error, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 1024*1024), 4*1024*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			if os.Getenv("NANO_WV_TRACE") == "1" {
				s := line
				if len(s) > 240 {
					s = s[:240] + "..."
				}
				fmt.Fprintln(os.Stderr, "[java->go]", s)
			}
			var head struct {
				WV       string ` + "`json:\"wv\"`" + `
				Probe    string ` + "`json:\"probe\"`" + `
				Key      string ` + "`json:\"key\"`" + `
				ValueRaw string ` + "`json:\"valueRaw\"`" + `
			}
			if err := json.Unmarshal([]byte(line), &head); err != nil {
				continue
			}
			switch {
			case head.WV != "":
				var wc host.WebViewCommand
				if err := json.Unmarshal([]byte(line), &wc); err == nil {
					wc.Raw = json.RawMessage(line)
					b.HandleCommand(wc)
				}
			case head.Probe == "eval":
				var decoded any
				val := head.ValueRaw
				if json.Unmarshal([]byte(head.ValueRaw), &decoded) == nil {
					switch v := decoded.(type) {
					case string:
						val = v
					case bool:
						if v {
							val = "true"
						} else {
							val = "false"
						}
					case nil:
						val = "null"
					default:
						bb, _ := json.Marshal(decoded)
						val = string(bb)
					}
				}
				ph.recordKV("eval:"+head.Key, val)
			case head.Probe == "event":
				ph.recordEvent(head.Key)
				if head.Key == "java-ready" {
					readyCh <- nil
				}
			}
		}
	}()

	select {
	case <-readyCh:
	case werr := <-procExitCh:
		return fmt.Errorf("Java harness exited early before ready: %v", werr)
	case <-time.After(30 * time.Second):
		return fmt.Errorf("Java harness did not become ready in 30s")
	}
	time.Sleep(200 * time.Millisecond)

	sendWV := func(m map[string]any) error { return ph.writeJSON(m) }

	stepLog("Java harness ready, starting Phase 1")
	// ---- Phase 1: load with headers & subresource interception ----
	if err := sendWV(map[string]any{"cmd": "loadHeaders", "url": baseURL + "/main?hdr=1"}); err != nil {
		return err
	}

	headersOK := false
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		for _, h := range mainHdrs {
			if h.Get("X-Custom-Test") == "custom-header-value-42" && h.Get("Referer") == "https://ref.example/base" {
				headersOK = true
			}
		}
		mu.Unlock()
		if headersOK {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !headersOK {
		return fmt.Errorf("boundary 1 FAILED: server did not receive X-Custom-Test/Referer headers on loadUrl(url, headers); got %+v", mainHdrs)
	}

	if _, err := ph.eval("hdr-page", "location.origin", 10*time.Second, func(v string) bool {
		return v == baseURL
	}); err != nil {
		return fmt.Errorf("boundary 1 page origin check failed (expected %s): %w", baseURL, err)
	}

	// Register bridges, then reload /main?p=1 so document-start hooks run before page scripts.
	if err := sendWV(map[string]any{"cmd": "setupBridges"}); err != nil {
		return err
	}
	time.Sleep(300 * time.Millisecond)
	if err := sendWV(map[string]any{"cmd": "load", "url": baseURL + "/main?p=1"}); err != nil {
		return err
	}

	wantExpr := "JSON.stringify({fI:window.__p.fetchI||null,fP:window.__p.fetchP||null,xI:window.__p.xhrI||null,xP:window.__p.xhrP||null,sI:window.__p.scriptI||null,sIL:!!window.__p.scriptIOnload,sG:window.__scriptGetter||null,sSA:window.__p.scriptSetattr||null,sP:window.__p.scriptPass||null,imgI:window.__p.imgI||null,imgP:window.__p.imgP||null,css:window.__p.cssI||null,ifF:window.__p.iframeFetch||null,doc:window.__docStartRan||null,android:typeof window.AndroidBridge})"
	_, err = ph.eval("all-probes", wantExpr, 35*time.Second, func(v string) bool {
		for _, k := range []string{"fI", "xI", "xP", "sI", "sSA", "sP", "imgI", "imgP", "css", "ifF"} {
			if strings.Contains(v, "\""+k+"\":null") || !strings.Contains(v, "\""+k+"\":") {
				return false
			}
		}
		return strings.Contains(v, "\"fP\":\"202|network-fetch-ok\"") &&
			strings.Contains(v, "\"fI\":\"201|intercepted-fetch-body-中文\"") &&
			strings.Contains(v, "\"sI\":\"host-script-1\"") &&
			strings.Contains(v, "\"sIL\":true") &&
			strings.Contains(v, "\"sSA\":\"host-script-2\"") &&
			strings.Contains(v, "\"sP\":\"script-passed-ok\"") &&
			strings.Contains(v, "\"imgI\":\"onload:1\"") &&
			strings.Contains(v, "\"imgP\":\"onload:1\"") &&
			strings.Contains(v, "\"css\":\"rgb(1, 2, 3)\"") &&
			strings.Contains(v, "\"ifF\":\"201|intercepted-frame-body\"") &&
			strings.Contains(v, "\"doc\":\"doc-start-ok\"")
	})
	if err != nil {
		last, _ := ph.getKV("eval:all-probes")
		diag, _ := ph.eval("diag-raw", "(function(){ return JSON.stringify({href: location.href, ready: window.__pReady, pKeys: window.__p ? Object.keys(window.__p) : null, bodyLen: document.body ? document.body.innerHTML.length : -1, sCnt: document.scripts.length, iCnt: document.images.length, scripts: Array.from(document.scripts).map(function(s){return s.src;}) }); })()", 5*time.Second, func(v string) bool { return v != "" })
		return fmt.Errorf("boundary 2 subresource interception incomplete: %w\nsnapshot: %s\ndiag: %s\nnetHits: %+v", err, last, diag, netHitsSnapshot(&mu, netHits))
	}

	lastAll, _ := ph.getKV("eval:all-probes")
	var allSnap map[string]any
	_ = json.Unmarshal([]byte(lastAll), &allSnap)
	if got, _ := allSnap["sG"].(string); !strings.HasSuffix(got, "/js/script-intercept.js") {
		return fmt.Errorf("script.src getter should preserve original URL, got %v", allSnap["sG"])
	}
	for _, pth := range []string{"/api/fetch-intercept", "/api/xhr-intercept", "/js/script-intercept.js", "/js/script-setattr.js", "/img/pixel-i.png", "/css/css-i.css", "/api/frame-fetch"} {
		if n := hitsOf(pth); n != 0 {
			return fmt.Errorf("intercepted %s was fetched over network %d times (should be 0)", pth, n)
		}
	}
	for pth, minN := range map[string]int{"/api/fetch-pass": 1, "/api/xhr-pass": 1, "/js/script-pass.js": 1, "/img/pixel-p.png": 1} {
		if n := hitsOf(pth); n < minN {
			return fmt.Errorf("passthrough %s should hit network at least %d time(s), got %d", pth, minN, n)
		}
	}
	if v, ok := allSnap["xI"].(string); !ok || !strings.HasPrefix(v, "200|xhr-intercept-ok") {
		return fmt.Errorf("xhr intercept unexpected result: %v", allSnap["xI"])
	}
	if v, ok := allSnap["xP"].(string); !ok || !strings.Contains(v, "network-xhr-ok|net-xhr") {
		return fmt.Errorf("xhr passthrough unexpected result: %v", allSnap["xP"])
	}

	if _, err := ph.eval("js-call", "(function(){ window.AndroidBridge.ping('ping-42'); window.TempBridge.touch('temp-7'); window.MsgPort.postMessage('hello-port'); return true; })()", 10*time.Second, isTruthyStr); err != nil {
		return fmt.Errorf("js bridge trigger failed: %w", err)
	}
	if _, err := ph.eval("js-call-res", "JSON.stringify({ping: window.__p.androidPing || null, touch: window.__p.tempTouch || null, reply: window.__p.msgReply || null})", 10*time.Second, func(v string) bool {
		return strings.Contains(v, "\"ping\":\"ping-42\"") && strings.Contains(v, "\"touch\":\"temp-7\"") && strings.Contains(v, "\"reply\":\"reply-from-java-hello-port\"")
	}); err != nil {
		last, _ := ph.getKV("eval:js-call-res")
		return fmt.Errorf("js bridge round trip failed: %w (last=%s)", err, last)
	}
	fmt.Println("PHASE 1 OK: headers, fetch/XHR/script/img/css/iframe interception, interface & message port")

	// ---- Phase 2: removals on live document + persistence across navigation ----
	if err := sendWV(map[string]any{"cmd": "removeBridges"}); err != nil {
		return err
	}
	if _, err := ph.eval("removed-live", "JSON.stringify({temp: typeof window.TempBridge, keep: window.KeepBridge, port: typeof window.MsgPort, android: typeof window.AndroidBridge})", 10*time.Second, func(v string) bool {
		return strings.Contains(v, "\"temp\":\"undefined\"") && strings.Contains(v, "\"keep\":\"page-owns-this\"") &&
			strings.Contains(v, "\"port\":\"undefined\"") && strings.Contains(v, "\"android\":\"object\"")
	}); err != nil {
		last, _ := ph.getKV("eval:removed-live")
		return fmt.Errorf("live removal did not clean interfaces/listeners on current page: %w (last=%s)", err, last)
	}

	if err := sendWV(map[string]any{"cmd": "load", "url": baseURL + "/main?p=2"}); err != nil {
		return err
	}
	if _, err := ph.eval("after-reload", "JSON.stringify({isP2: location.search.indexOf('p=2') !== -1, doc: typeof window.__docStartRan, port: typeof window.MsgPort, temp: typeof window.TempBridge, keep: typeof window.KeepBridge, android: typeof window.AndroidBridge})", 15*time.Second, func(v string) bool {
		return strings.Contains(v, "\"isP2\":true") && strings.Contains(v, "\"doc\":\"undefined\"") &&
			strings.Contains(v, "\"port\":\"undefined\"") && strings.Contains(v, "\"temp\":\"undefined\"") &&
			strings.Contains(v, "\"keep\":\"undefined\"") && strings.Contains(v, "\"android\":\"object\"")
	}); err != nil {
		last, _ := ph.getKV("eval:after-reload")
		return fmt.Errorf("navigation did not respect script/interface removal state: %w (last=%s)", err, last)
	}
	if _, err := ph.eval("js-call-2", "(function(){ window.__p.androidPing = null; window.AndroidBridge.ping('after-reload'); return true; })()", 10*time.Second, isTruthyStr); err != nil {
		return err
	}
	if _, err := ph.eval("js-call-2-res", "(window.__p.androidPing || '')", 10*time.Second, func(v string) bool {
		return v == "after-reload"
	}); err != nil {
		return fmt.Errorf("remaining interface failed after reload: %w", err)
	}
	fmt.Println("PHASE 2 OK: removeInterface/removeListener/removeScript on live page and across navigation")

	// ---- Phase 2.5: AndroidX SupportLibReflectionUtil glue path (document-start ScriptHandler & WebMessageListener) ----
	if err := sendWV(map[string]any{"cmd": "glueSetup"}); err != nil {
		return err
	}
	if err := sendWV(map[string]any{"cmd": "load", "url": baseURL + "/main?glue=1"}); err != nil {
		return err
	}
	if _, err := ph.eval("glue-live", "JSON.stringify({gs: window.__glueScript||'', gp: typeof window.GluePort})", 12*time.Second, func(v string) bool {
		return strings.Contains(v, "glue-doc-ok") && strings.Contains(v, "\"gp\":\"object\"")
	}); err != nil {
		return fmt.Errorf("glue document-start script/listener not installed: %w", err)
	}
	if _, err := ph.eval("glue-send", "(function(){ window.__glueEcho = ''; window.GluePort.onmessage = function(e){ window.__glueEcho = e.data; }; window.GluePort.postMessage('hello-from-page'); return true; })()", 10*time.Second, isTruthyStr); err != nil {
		return err
	}
	if _, err := ph.eval("glue-echo", "(window.__glueEcho || '')", 12*time.Second, func(v string) bool {
		return v == "glue-reply-ack"
	}); err != nil {
		return fmt.Errorf("glue message listener reply failed: %w", err)
	}
	if err := sendWV(map[string]any{"cmd": "glueRemove"}); err != nil {
		return err
	}
	if err := sendWV(map[string]any{"cmd": "load", "url": baseURL + "/main?glue=2"}); err != nil {
		return err
	}
	if _, err := ph.eval("glue-gone", "JSON.stringify({gs: typeof window.__glueScript, gp: typeof window.GluePort})", 12*time.Second, func(v string) bool {
		return strings.Contains(v, "\"gs\":\"undefined\"") && strings.Contains(v, "\"gp\":\"undefined\"")
	}); err != nil {
		return fmt.Errorf("glue remove() / removeWebMessageListener did not persist across navigation: %w", err)
	}
	fmt.Println("PHASE 2.5 OK: SupportLibReflectionUtil document-start remove() and removeWebMessageListener")

	// ---- Phase 3: destroy() cleanup ----
	b.mu.Lock()
	_, winBefore := b.windows[1]
	_, cfgBefore := b.viewConfig[1]
	b.mu.Unlock()
	if !winBefore || !cfgBefore {
		return fmt.Errorf("expected view 1 tracked in Go bridge before destroy (win=%v cfg=%v)", winBefore, cfgBefore)
	}
	if err := sendWV(map[string]any{"cmd": "destroy"}); err != nil {
		return err
	}
	cleaned := false
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		b.mu.Lock()
		_, wOK := b.windows[1]
		_, cOK := b.viewConfig[1]
		b.mu.Unlock()
		if !wOK && !cOK {
			cleaned = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !cleaned {
		return fmt.Errorf("view 1 was not removed from b.windows/b.viewConfig after destroy")
	}
	_ = ph.writeJSON(map[string]any{"cmd": "quit"})
	_ = stdin.Close()
	select {
	case werr := <-procExitCh:
		if werr != nil {
			return fmt.Errorf("java harness exited with error: %w", werr)
		}
	case <-time.After(20 * time.Second):
		_ = jcmd.Process.Kill()
		return fmt.Errorf("java harness did not exit within 20s after quit")
	}
	mygo.App.Quit()
	fmt.Println("PHASE 3 OK: destroy cleanup and clean JVM exit")
	return nil
}

func netHitsSnapshot(mu *sync.Mutex, m map[string]int) map[string]int {
	mu.Lock()
	defer mu.Unlock()
	out := make(map[string]int, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

const fullWVMainHTML = ` + "`" + `<!doctype html>
<html>
<head><meta charset="utf-8"><title>WvProbe</title></head>
<body>
<iframe src="/frame" style="width:100px;height:100px"></iframe>
<script>
window.__p = window.__p || {};
window.__pReady = true;
if (location.search.indexOf('p=1') !== -1) {
  var p = window.__p;
  fetch('/api/fetch-intercept', {method:'POST', headers:{'X-Fetch-Hdr':'hdr-val-7'}})
    .then(function(r){ return r.text().then(function(t){ p.fetchI = r.status + '|' + t; }); })
    .catch(function(e){ p.fetchI = 'ERR:' + e; });
  fetch('/api/fetch-pass')
    .then(function(r){ return r.text().then(function(t){ p.fetchP = r.status + '|' + t; }); })
    .catch(function(e){ p.fetchP = 'ERR:' + e; });

  var x1 = new XMLHttpRequest();
  x1.open('GET', '/api/xhr-intercept');
  x1.setRequestHeader('X-Xhr-Hdr', 'xhr-hdr-9');
  x1.onload = function(){ p.xhrI = x1.status + '|' + x1.responseText; };
  x1.send();

  var x2 = new XMLHttpRequest();
  x2.open('GET', '/api/xhr-pass');
  x2.onload = function(){ p.xhrP = x2.status + '|' + x2.responseText + '|' + x2.getResponseHeader('x-net'); };
  x2.send();

  var s1 = document.createElement('script');
  s1.onload = function(){ p.scriptIOnload = true; };
  s1.src = '/js/script-intercept.js';
  window.__scriptGetter = s1.src;
  document.head.appendChild(s1);

  var s2 = document.createElement('script');
  s2.setAttribute('src', '/js/script-setattr.js');
  document.head.appendChild(s2);

  var s3 = document.createElement('script');
  s3.src = '/js/script-pass.js';
  document.head.appendChild(s3);

  var im1 = new Image();
  im1.onload = function(){ p.imgI = 'onload:' + im1.naturalWidth; };
  im1.onerror = function(){ p.imgI = 'onerror'; };
  im1.src = '/img/pixel-i.png';

  var im2 = new Image();
  im2.onload = function(){ p.imgP = 'onload:' + im2.naturalWidth; };
  im2.src = '/img/pixel-p.png';

  var l1 = document.createElement('link');
  l1.rel = 'stylesheet';
  l1.onload = function(){
    var d = document.createElement('div');
    d.className = 'probe-css';
    document.body.appendChild(d);
    p.cssI = getComputedStyle(d).color;
  };
  l1.href = '/css/css-i.css';
  document.head.appendChild(l1);

  window.addEventListener('message', function(ev){
    if (ev.data && ev.data.__iframeFetch) p.iframeFetch = ev.data.__iframeFetch;
  });
}
</script>
</body>
</html>` + "`" + `

const wvProbeHarnessJava = ` + "`" + `import android.content.Context;
import android.webkit.JavascriptInterface;
import android.webkit.ValueCallback;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import java.io.*;
import java.lang.reflect.InvocationHandler;
import java.lang.reflect.Method;
import java.nio.charset.StandardCharsets;
import java.util.*;
import kotlinx.serialization.json.Json;
import kotlinx.serialization.json.JsonElement;
import kotlinx.serialization.json.JsonElementKt;
import kotlinx.serialization.json.JsonObject;
import yomi.host.Protocol;
import yomi.host.WebViews;

public class WvProbeHarness {
    private static PrintStream protoOut;
    interface GlueMethods {
        Object createWebView(Object wv);
        Object addDocumentStartJavaScript(String s, String[] rules);
        void addWebMessageListener(String name, String[] rules, InvocationHandler h);
        void removeWebMessageListener(String name);
        void remove();
        void postMessage(String s);
    }

    private static WebView wv;
    private static Object glueScriptHandler;
    private static Object glueProvider;
    private static int docScriptId;
    private static volatile String baseURL;

    public interface DummyMethods {
        String getData();
        void postMessage(String s);
    }

    private static String jstr(String s) {
        if (s == null) return "null";
        StringBuilder b = new StringBuilder("\"");
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            switch (c) {
                case '"': b.append("\\\""); break;
                case '\\': b.append("\\\\"); break;
                case '\n': b.append("\\n"); break;
                case '\r': b.append("\\r"); break;
                case '\t': b.append("\\t"); break;
                default:
                    if (c < 0x20) b.append(String.format("\\u%04x", (int) c));
                    else b.append(c);
            }
        }
        return b.append("\"").toString();
    }

    private static void emit(String line) {
        synchronized (WvProbeHarness.class) {
            protoOut.print(line + "\n");
            protoOut.flush();
        }
    }

    public static class AndroidApi {
        @JavascriptInterface
        public void ping(String s) {
            wv.evaluateJavascript("window.__p.androidPing = " + jstr(s) + "; true;", null);
        }
    }

    public static class TempApi {
        @JavascriptInterface
        public void touch(String s) {
            wv.evaluateJavascript("window.__p.tempTouch = " + jstr(s) + "; true;", null);
        }
    }

    public static class KeepApi {
        @JavascriptInterface
        public void noop() {}
    }

    private static String headerVal(Map<String, String> h, String name) {
        if (h == null) return null;
        for (Map.Entry<String, String> e : h.entrySet()) {
            if (e.getKey().equalsIgnoreCase(name)) return e.getValue();
        }
        return null;
    }

    private static WebResourceResponse resp(int status, String mime, String bodyStr) throws IOException {
        byte[] bytes = bodyStr.getBytes(StandardCharsets.UTF_8);
        Map<String, String> headers = new HashMap<>();
        headers.put("Content-Type", mime);
        return new WebResourceResponse(mime, "utf-8", status, "OK", headers, new ByteArrayInputStream(bytes));
    }

    public static void main(String[] args) throws Exception {
        protoOut = new PrintStream(new FileOutputStream(FileDescriptor.out), true, StandardCharsets.UTF_8);
        Protocol.INSTANCE.setOut(protoOut);
        System.setOut(System.err);

        String dataDir = args[0];
        baseURL = args[1];
        new File(dataDir).mkdirs();
        Context ctx = new Context();
		wv = new WebView(ctx);

		wv.setWebChromeClient(new android.webkit.WebChromeClient() {
			@Override public boolean onConsoleMessage(android.webkit.ConsoleMessage m) {
				System.err.println("PAGE_CONSOLE [" + m.messageLevel() + "]: " + m.message());
				return true;
			}
		});
		wv.setWebViewClient(new WebViewClient() {
            @Override
            public WebResourceResponse shouldInterceptRequest(WebView view, WebResourceRequest req) {
                try {
                    String path = req.getUrl().getPath();
                    Map<String, String> h = req.getRequestHeaders();
                    switch (path) {
                        case "/api/fetch-intercept":
                            if (!"hdr-val-7".equals(headerVal(h, "X-Fetch-Hdr"))) {
                                return resp(400, "text/plain; charset=utf-8", "MISSING-FETCH-HEADER");
                            }
                            return resp(201, "text/plain; charset=utf-8", "intercepted-fetch-body-中文");
                        case "/api/xhr-intercept":
                            if (!"xhr-hdr-9".equals(headerVal(h, "X-Xhr-Hdr"))) {
                                return resp(400, "text/plain; charset=utf-8", "MISSING-XHR-HEADER");
                            }
                            return resp(200, "text/plain; charset=utf-8", "xhr-intercept-ok-中文");
                        case "/js/script-intercept.js":
                            return resp(200, "application/javascript", "window.__p.scriptI = 'host-script-1';");
                        case "/js/script-setattr.js":
                            return resp(200, "application/javascript", "window.__p.scriptSetattr = 'host-script-2';");
                        case "/img/pixel-i.png": {
                            byte[] png = Base64.getDecoder().decode("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=");
                            Map<String, String> headers = new HashMap<>();
                            headers.put("Content-Type", "image/png");
                            return new WebResourceResponse("image/png", null, 200, "OK", headers, new ByteArrayInputStream(png));
                        }
                        case "/css/css-i.css":
                            return resp(200, "text/css", ".probe-css { color: rgb(1, 2, 3); }");
                        case "/api/frame-fetch":
                            return resp(201, "text/plain; charset=utf-8", "intercepted-frame-body");
                        default:
                            return null;
                    }
                } catch (Throwable t) {
                    t.printStackTrace(System.err);
                    return null;
                }
            }
        });

        docScriptId = wv.addDocumentStartScript$yomi_host("window.__docStartRan = 'doc-start-ok';", Collections.singletonList("*"));

        Method getDataM = DummyMethods.class.getMethod("getData");
        Method postMsgM = DummyMethods.class.getMethod("postMessage", String.class);
        InvocationHandler listener = new InvocationHandler() {
            @Override
            public Object invoke(Object proxy, Method method, Object[] a) throws Throwable {
                if ("onPostMessage".equals(method.getName())) {
                    Object msgObj = a[1];
                    Object replyObj = a[4];
                    String data = (String) ((InvocationHandler) msgObj).invoke(null, getDataM, null);
                    ((InvocationHandler) replyObj).invoke(null, postMsgM, new Object[]{"reply-from-java-" + data});
                }
                return null;
            }
        };
        wv.addMessageListener$yomi_host("MsgPort", Collections.singletonList("*"), listener);

        Thread reader = new Thread(() -> {
            try {
                BufferedReader br = new BufferedReader(new InputStreamReader(System.in, StandardCharsets.UTF_8));
                String line;
                while ((line = br.readLine()) != null) {
                    line = line.trim();
                    if (line.isEmpty()) continue;
                    JsonObject obj = (JsonObject) Json.Default.parseToJsonElement(line);
                    if (obj.get("wvEvent") != null) {
                        WebViews.INSTANCE.onEvent(obj);
                        continue;
                    }
                    Object cmdObj = obj.get("cmd");
                    String cmd = cmdObj == null ? "" : JsonElementKt.getContentOrNull(JsonElementKt.getJsonPrimitive((JsonElement) cmdObj));
                    String url = obj.get("url") == null ? "" : JsonElementKt.getContentOrNull(JsonElementKt.getJsonPrimitive((JsonElement) obj.get("url")));
                    switch (cmd) {
                        case "loadHeaders": {
                            Map<String, String> h = new LinkedHashMap<>();
                            h.put("X-Custom-Test", "custom-header-value-42");
                            h.put("Referer", "https://ref.example/base");
                            wv.loadUrl(url, h);
                            break;
                        }
                        case "load":
                            wv.loadUrl(url);
                            break;
                        case "setupBridges":
                            wv.addJavascriptInterface(new AndroidApi(), "AndroidBridge");
                            wv.addJavascriptInterface(new TempApi(), "TempBridge");
                            wv.addJavascriptInterface(new KeepApi(), "KeepBridge");
                            break;
                        case "glueSetup":
                            try {
                                Class<?> gcls = Class.forName("org.chromium.support_lib_glue.SupportLibReflectionUtil");
                                Object factory = gcls.getMethod("createWebViewProviderFactory").invoke(null);
                                InvocationHandler facH = (InvocationHandler) factory;
                                Method mCreate = GlueMethods.class.getMethod("createWebView", Object.class);
                                glueProvider = facH.invoke(null, mCreate, new Object[]{ wv });
                                InvocationHandler provH = (InvocationHandler) glueProvider;
                                Method mAddScript = GlueMethods.class.getMethod("addDocumentStartJavaScript", String.class, String[].class);
                                glueScriptHandler = provH.invoke(null, mAddScript, new Object[]{ "window.__glueScript = 'glue-doc-ok';", new String[]{"*"} });
                                Method mAddListener = GlueMethods.class.getMethod("addWebMessageListener", String.class, String[].class, InvocationHandler.class);
                                provH.invoke(null, mAddListener, new Object[]{ "GluePort", new String[]{"*"}, new InvocationHandler() {
                                    @Override public Object invoke(Object proxy, Method m, Object[] args) throws Throwable {
                                        if (m.getName().equals("onPostMessage") && args != null && args.length >= 5) {
                                            Method mPost = GlueMethods.class.getMethod("postMessage", String.class);
                                            InvocationHandler replyH = (InvocationHandler) args[4];
                                            replyH.invoke(null, mPost, new Object[]{ "glue-reply-ack" });
                                        }
                                        return null;
                                    }
                                } });
                            } catch (Throwable t) {
                                t.printStackTrace();
                                System.exit(3);
                            }
                            break;
                        case "glueRemove":
                            try {
                                ((InvocationHandler) glueScriptHandler).invoke(null, GlueMethods.class.getMethod("remove"), null);
                                InvocationHandler provH = (InvocationHandler) glueProvider;
                                provH.invoke(null, GlueMethods.class.getMethod("removeWebMessageListener", String.class), new Object[]{ "GluePort" });
                            } catch (Throwable t) {
                                t.printStackTrace();
                                System.exit(3);
                            }
                            break;
                        case "removeBridges":
                            wv.evaluateJavascript("window.KeepBridge = 'page-owns-this'; true;", new ValueCallback<String>() {
                                @Override public void onReceiveValue(String value) {
                                    wv.removeJavascriptInterface("TempBridge");
                                    wv.removeJavascriptInterface("KeepBridge");
                                    wv.removeMessageListener$yomi_host("MsgPort");
                                    wv.removeDocumentStartScript$yomi_host(docScriptId);
                                }
                            });
                            break;
                        case "eval": {
                            String key = JsonElementKt.getContentOrNull(JsonElementKt.getJsonPrimitive((JsonElement) obj.get("key")));
                            String js = JsonElementKt.getContentOrNull(JsonElementKt.getJsonPrimitive((JsonElement) obj.get("js")));
                            wv.evaluateJavascript(js, new ValueCallback<String>() {
                                @Override public void onReceiveValue(String value) {
                                    emit("{\"probe\":\"eval\",\"key\":" + jstr(key) + ",\"valueRaw\":" + jstr(value == null ? "null" : value) + "}");
                                }
                            });
                            break;
                        }
                        case "destroy":
                            wv.destroy();
                            break;
                        case "quit":
                            emit("{\"probe\":\"event\",\"key\":\"java-exit\"}");
                            System.exit(0);
                            return;
                        default:
                            break;
                    }
                }
            } catch (Throwable t) {
                t.printStackTrace(System.err);
                System.exit(2);
            }
        }, "wv-harness-stdin");
        reader.setDaemon(true);
        reader.start();

        emit("{\"probe\":\"event\",\"key\":\"java-ready\"}");

        Thread msgBinder = new Thread(() -> {
            try {
                while (true) {
                    Thread.sleep(500);
                    wv.evaluateJavascript("if (window.MsgPort && !window.MsgPort.__bound) { window.MsgPort.__bound = true; window.MsgPort.onmessage = function(e){ window.__p = window.__p || {}; window.__p.msgReply = e.data; }; } true", null);
                }
            } catch (Throwable ignored) {}
        }, "msg-binder");
        msgBinder.setDaemon(true);
        msgBinder.start();

        Thread.currentThread().join();
    }
}
` + "`" + `
`
