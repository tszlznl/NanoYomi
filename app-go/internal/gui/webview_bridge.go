package gui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/protocol"
	"github.com/tszlznl/nanoyomi-mygo/internal/host"
)

const bridgeConfigScheme = "yomi-wv"
const bridgeConsolePrefix = "__YOMI_MSG__"
const bridgeChunkSize = 2000
const maxBridgeChunks = 64

// webViewHost abstracts host.Client calls used by the WebView bridge so tests can inject a fake host.
type webViewHost interface {
	SendWebViewEvent(event string, view int64, extra map[string]any) error
	SetCookies(ctx context.Context, rawURL string, cookies []string) error
	SetUserAgent(ctx context.Context, rawURL, userAgent string) error
}

type wvScript struct {
	ID     int64    `json:"id"`
	Script string   `json:"script"`
	Rules  []string `json:"rules"`
}

type viewWebConfig struct {
	Interfaces map[string]bool
	Listeners  map[string]bool
	Scripts    []wvScript
}

type bridgeChunkGroup struct {
	parts   []string
	got     int
	total   int
	expires time.Time
}

// WebViewBridge relays host "wv" commands and page JavaScript bridge events to MyGo windows.
type WebViewBridge struct {
	host webViewHost

	mu         sync.Mutex
	windows    map[int64]*mygo.Window
	viewConfig map[int64]*viewWebConfig

	nextScriptID atomic.Int64

	chunkMu sync.Mutex
	chunks  map[string]*bridgeChunkGroup

	imgRulesOnce sync.Once
	imgRules     *mygo.ContentRules
}

var (
	bridgeSchemeOnce sync.Once
	activeBridge     atomic.Pointer[WebViewBridge]
)

func NewWebViewBridge(h *host.Client) *WebViewBridge {
	var wh webViewHost
	if h != nil {
		wh = h
	}
	return newWebViewBridge(wh)
}

func newWebViewBridge(wh webViewHost) *WebViewBridge {
	b := &WebViewBridge{
		host:       wh,
		windows:    make(map[int64]*mygo.Window),
		viewConfig: make(map[int64]*viewWebConfig),
		chunks:     make(map[string]*bridgeChunkGroup),
	}
	bridgeSchemeOnce.Do(func() {
		_ = protocol.HandleFunc(bridgeConfigScheme, func(w http.ResponseWriter, r *http.Request) {
			if cur := activeBridge.Load(); cur != nil {
				cur.serveBridgeConfig(w, r)
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.WriteHeader(http.StatusServiceUnavailable)
		})
	})
	activeBridge.Store(b)
	return b
}

// OpenChallenge opens a native WebView window for a Cloudflare challenge and syncs
// the resulting cookies and User-Agent back to the host when the window closes.
func (b *WebViewBridge) OpenChallenge(ch host.ChallengeInfo, onSynced func(count int, err error)) {
	mygo.App.WhenReady(func() {
		// Load after setting User-Agent so the challenge page sees the User-Agent its cf_clearance is bound to.
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:  "Cloudflare 验证 — 完成后关闭窗口即可同步 Cookie",
			Width:  980,
			Height: 720,
			URL:    "about:blank",
		})
		if ch.UserAgent != "" && win.Page() != nil {
			win.Page().SetUserAgent(ch.UserAgent)
		}
		if p := win.Page(); p != nil {
			_ = p.LoadURL(ch.URL)
		}
		win.OnClose(func(_ *mygo.CloseEvent) {
			go func() {
				n, err := b.SyncCookiesToHost(context.Background(), ch.URL, ch.UserAgent)
				if onSynced != nil {
					onSynced(n, err)
				}
			}()
		})
	})
}

func (b *WebViewBridge) bindPageEvents(viewID int64, page *mygo.Page) {
	if page == nil {
		return
	}
	page.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if b.host != nil && e != nil && e.URL != "" {
			_ = b.host.SendWebViewEvent("pageStarted", viewID, map[string]any{"url": e.URL})
		}
	})
	page.OnDidFinishLoad(func() {
		if b.host != nil {
			u := page.URL()
			_ = b.host.SendWebViewEvent("pageFinished", viewID, map[string]any{"url": u})
		}
	})
	page.OnConsoleMessage(func(m mygo.ConsoleMessage) {
		if b.handleConsoleText(viewID, m.Text) {
			return
		}
		if b.host != nil {
			_ = b.host.SendWebViewEvent("console", viewID, map[string]any{
				"message": m.Text,
				"source":  m.URL,
				"line":    m.Line,
				"level":   consoleLevelName(m.Level),
			})
		}
	})
	page.OnRenderProcessGone(func(reason string) {
		if b.host == nil {
			return
		}
		crashed := !strings.Contains(strings.ToLower(reason), "clean")
		_ = b.host.SendWebViewEvent("gone", viewID, map[string]any{"crashed": crashed})
	})
}

func consoleLevelName(l mygo.ConsoleLevel) string {
	switch l {
	case mygo.ConsoleInfo:
		return "INFO"
	case mygo.ConsoleWarn:
		return "WARN"
	case mygo.ConsoleError:
		return "ERROR"
	case mygo.ConsoleDebug:
		return "DEBUG"
	default:
		return "LOG"
	}
}

// getOrCreateWindow returns the tracked window for view or lazily creates one.
// Must be called from inside mygo.App.WhenReady (UI thread).
func (b *WebViewBridge) getOrCreateWindow(cmd host.WebViewCommand, hidden bool) *mygo.Window {
	b.mu.Lock()
	win := b.windows[cmd.View]
	b.mu.Unlock()
	if win != nil {
		return win
	}

	wOpts := mygo.WindowOptions{
		Title:  fmt.Sprintf("NanoYomi WebView #%d", cmd.View),
		Width:  980,
		Height: 720,
		URL:    "about:blank",
		Hidden: hidden,
		Page: mygo.PageOptions{
			PreloadScript:    preloadScriptForView(cmd.View),
			PreloadAllFrames: true,
		},
	}
	if w, h := intField(cmd.Raw, "width"), intField(cmd.Raw, "height"); w > 0 && h > 0 {
		wOpts.Width, wOpts.Height = w, h
	}
	if hidden {
		wOpts.Title = fmt.Sprintf("NanoYomi Hidden WebView #%d", cmd.View)
	}
	win = mygo.NewWindow(wOpts)
	b.bindPageEvents(cmd.View, win.Page())

	b.mu.Lock()
	if existing := b.windows[cmd.View]; existing != nil {
		b.mu.Unlock()
		win.Close()
		return existing
	}
	b.windows[cmd.View] = win
	b.mu.Unlock()

	viewID := cmd.View
	win.OnClose(func(_ *mygo.CloseEvent) {
		b.mu.Lock()
		tracked := b.windows[viewID] == win
		if tracked {
			delete(b.windows, viewID)
		}
		b.mu.Unlock()

		if tracked && b.host != nil {
			go func() {
				var u string
				mygo.App.WhenReady(func() {
					if p := win.Page(); p != nil {
						u = p.URL()
					}
					if u != "" {
						_, _ = b.SyncCookiesToHost(context.Background(), u, "")
					}
				})
			}()
			_ = b.host.SendWebViewEvent("presentClosed", viewID, nil)
		}
	})
	return win
}

// HandleCommand processes host-initiated "wv" messages per WebView.kt and WebViews.kt.
// It only schedules lightweight work and returns immediately so the host's NDJSON reader never blocks.
func (b *WebViewBridge) HandleCommand(cmd host.WebViewCommand) {
	switch cmd.Op {
	case "create":
		hidden := cmd.View != 0
		w, h := intField(cmd.Raw, "width"), intField(cmd.Raw, "height")
		mygo.App.WhenReady(func() {
			win := b.getOrCreateWindow(cmd, hidden)
			if w > 0 && h > 0 && win != nil {
				win.SetSize(w, h)
			}
		})

	case "present":
		// WebViews.present sends only view id; the view may already exist hidden or be created now.
		mygo.App.WhenReady(func() {
			win := b.getOrCreateWindow(cmd, false)
			win.Show()
		})

	case "unpresent":
		// Dismiss the dialog window without destroying the underlying WebView (host only calls unpresent on dialog dismiss).
		mygo.App.WhenReady(func() {
			b.mu.Lock()
			win := b.windows[cmd.View]
			b.mu.Unlock()
			if win != nil {
				win.Hide()
			}
		})

	case "destroy":
		b.mu.Lock()
		win, ok := b.windows[cmd.View]
		if ok {
			delete(b.windows, cmd.View)
		}
		b.mu.Unlock()
		if ok && win != nil {
			win.Close()
		}

	case "load":
		mygo.App.WhenReady(func() {
			win := b.getOrCreateWindow(cmd, true)
			if p := win.Page(); p != nil && cmd.URL != "" {
				// Note: MyGo Page.LoadURL has no per-navigation extra HTTP header parameter.
				_ = p.LoadURL(cmd.URL)
			}
		})

	case "loadHtml":
		var body struct {
			HTML    string `json:"html"`
			BaseURL string `json:"baseUrl"`
		}
		_ = json.Unmarshal(cmd.Raw, &body)
		mygo.App.WhenReady(func() {
			win := b.getOrCreateWindow(cmd, true)
			if p := win.Page(); p != nil {
				base := body.BaseURL
				if base == "" {
					base = "about:blank"
				}
				p.LoadHTML(body.HTML, base)
			}
		})

	case "settings":
		var s struct {
			UserAgent string `json:"userAgent"`
			Images    *bool  `json:"images"`
		}
		_ = json.Unmarshal(cmd.Raw, &s)
		mygo.App.WhenReady(func() {
			win := b.getOrCreateWindow(cmd, true)
			p := win.Page()
			if p == nil {
				return
			}
			if s.UserAgent != "" {
				p.SetUserAgent(s.UserAgent)
			}
			if s.Images != nil {
				if *s.Images {
					p.SetContentRules()
				} else if rule := b.imageBlockRules(); rule != nil {
					p.SetContentRules(rule)
				}
			}
		})

	case "resize":
		w, h := intField(cmd.Raw, "width"), intField(cmd.Raw, "height")
		if w <= 0 || h <= 0 {
			return
		}
		mygo.App.WhenReady(func() {
			b.mu.Lock()
			win := b.windows[cmd.View]
			b.mu.Unlock()
			if win != nil {
				win.SetSize(w, h)
			}
		})

	case "addInterface":
		name := stringField(cmd.Raw, "name")
		if name == "" {
			return
		}
		b.mu.Lock()
		cfg := b.ensureViewConfigLocked(cmd.View)
		cfg.Interfaces[name] = true
		b.mu.Unlock()
		b.runJSOnView(cmd.View, `(function(){`+installInterfaceJS+`; window.__yomiInstallInterface(`+strconv.Quote(name)+`); })()`)

	case "addListener":
		name := stringField(cmd.Raw, "name")
		if name == "" {
			return
		}
		b.mu.Lock()
		cfg := b.ensureViewConfigLocked(cmd.View)
		cfg.Listeners[name] = true
		b.mu.Unlock()
		b.runJSOnView(cmd.View, `(function(){`+installListenerJS+`; window.__yomiInstallListener(`+strconv.Quote(name)+`); })()`)

	case "addScript":
		var body struct {
			Script string   `json:"script"`
			Rules  []string `json:"rules"`
		}
		_ = json.Unmarshal(cmd.Raw, &body)
		if body.Script == "" {
			return
		}
		sc := wvScript{ID: b.nextScriptID.Add(1), Script: body.Script, Rules: body.Rules}
		b.mu.Lock()
		cfg := b.ensureViewConfigLocked(cmd.View)
		cfg.Scripts = append(cfg.Scripts, sc)
		b.mu.Unlock()
		rawSc, _ := json.Marshal([]wvScript{sc})
		b.runJSOnView(cmd.View, `(function(){`+installScriptHelperJS+`; window.__yomiInstallScripts(`+string(rawSc)+`); })()`)

	case "stop":
		mygo.App.WhenReady(func() {
			b.mu.Lock()
			win := b.windows[cmd.View]
			b.mu.Unlock()
			if win != nil && win.Page() != nil {
				win.Page().Stop()
			}
		})

	case "touch":
		// WebView.kt dispatchTouchEvent sends Android action codes (0=down, 1=up, 2=move, 3=cancel)
		// and CSS pixel coordinates. MyGo has no synthetic touch API, so synthesize DOM events at that point.
		action := intField(cmd.Raw, "action")
		x := floatField(cmd.Raw, "x")
		y := floatField(cmd.Raw, "y")
		b.runJSOnView(cmd.View, touchScript(action, x, y))

	case "eval":
		mygo.App.WhenReady(func() {
			win := b.getOrCreateWindow(cmd, true)
			page := win.Page()
			if page == nil || b.host == nil {
				return
			}
			cb := cmd.Cb
			script := cmd.Script
			viewID := cmd.View
			go func() {
				res, err := page.Eval(script)
				// WebViews.kt passes `value` straight to ValueCallback<String>.onReceiveValue:
				// Android's evaluateJavascript contract is a JSON-encoded result string ("null" when absent/error).
				val := "null"
				if err == nil && res != nil {
					if raw, mErr := json.Marshal(res); mErr == nil {
						val = string(raw)
					}
				}
				if cb != 0 {
					_ = b.host.SendWebViewEvent("eval", viewID, map[string]any{
						"cb":    cb,
						"value": val,
					})
				}
			}()
		})

	case "cookies":
		// WebViews.cookiesStored sends Set-Cookie strings for cmd.URL from HostCookieJar.
		if cmd.URL == "" {
			return
		}
		for _, raw := range cmd.Cookies {
			if ck, ok := parseSetCookie(raw, cmd.URL); ok {
				_ = mygo.Cookies.Set(ck)
			}
		}
	}
}

func (b *WebViewBridge) runJSOnView(viewID int64, js string) {
	mygo.App.WhenReady(func() {
		b.mu.Lock()
		win := b.windows[viewID]
		b.mu.Unlock()
		if win == nil || win.Page() == nil {
			return
		}
		go func(p *mygo.Page, code string) { _, _ = p.Eval(code) }(win.Page(), js)
	})
}

func (b *WebViewBridge) imageBlockRules() *mygo.ContentRules {
	b.imgRulesOnce.Do(func() {
		rule, err := mygo.CompileContentRules("yomi-wv-no-images", `[{"trigger":{"url-filter":".*","resource-type":["image"]},"action":{"type":"block"}}]`)
		if err == nil {
			b.imgRules = rule
		}
	})
	return b.imgRules
}

func (b *WebViewBridge) ensureViewConfigLocked(view int64) *viewWebConfig {
	cfg := b.viewConfig[view]
	if cfg == nil {
		cfg = &viewWebConfig{
			Interfaces: make(map[string]bool),
			Listeners:  make(map[string]bool),
		}
		b.viewConfig[view] = cfg
	}
	return cfg
}

// serveBridgeConfig serves synchronous document-start config lookups from PreloadScript.
func (b *WebViewBridge) serveBridgeConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	trimmed := strings.Trim(r.URL.Path, "/")
	if trimmed == "" {
		trimmed = strings.Trim(r.URL.Host, "/")
	}
	if i := strings.LastIndexByte(trimmed, '/'); i >= 0 {
		trimmed = trimmed[i+1:]
	}
	viewID, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	type cfgOut struct {
		Interfaces []string   `json:"interfaces"`
		Listeners  []string   `json:"listeners"`
		Scripts    []wvScript `json:"scripts"`
	}
	out := cfgOut{Interfaces: []string{}, Listeners: []string{}, Scripts: []wvScript{}}

	b.mu.Lock()
	if cfg := b.viewConfig[viewID]; cfg != nil {
		for k := range cfg.Interfaces {
			out.Interfaces = append(out.Interfaces, k)
		}
		for k := range cfg.Listeners {
			out.Listeners = append(out.Listeners, k)
		}
		out.Scripts = append(out.Scripts, cfg.Scripts...)
	}
	b.mu.Unlock()

	sort.Strings(out.Interfaces)
	sort.Strings(out.Listeners)
	_ = json.NewEncoder(w).Encode(out)
}

// handleConsoleText returns true when text belonged to the internal page->Go bridge transport.
func (b *WebViewBridge) handleConsoleText(viewID int64, text string) bool {
	if !strings.HasPrefix(text, bridgeConsolePrefix) {
		return false
	}
	rest := text[len(bridgeConsolePrefix):]
	colon1 := strings.IndexByte(rest, ':')
	if colon1 <= 0 {
		return true
	}
	colon2 := strings.IndexByte(rest[colon1+1:], ':')
	if colon2 < 0 {
		return true
	}
	cid := rest[:colon1]
	idxTotal := rest[colon1+1 : colon1+1+colon2]
	payloadPart := rest[colon1+1+colon2+1:]

	slash := strings.IndexByte(idxTotal, '/')
	if slash < 0 {
		return true
	}
	idx, err1 := strconv.Atoi(idxTotal[:slash])
	total, err2 := strconv.Atoi(idxTotal[slash+1:])
	if err1 != nil || err2 != nil || total < 1 || total > maxBridgeChunks || idx < 1 || idx > total {
		return true
	}

	if total == 1 {
		b.decodeBridgePayload(viewID, payloadPart)
		return true
	}

	key := strconv.FormatInt(viewID, 10) + ":" + cid
	var assembled string
	ready := false

	b.chunkMu.Lock()
	now := time.Now()
	for k, g := range b.chunks {
		if now.After(g.expires) {
			delete(b.chunks, k)
		}
	}
	g := b.chunks[key]
	if g == nil {
		g = &bridgeChunkGroup{parts: make([]string, total), total: total, expires: now.Add(30 * time.Second)}
		b.chunks[key] = g
	}
	if g.total == total && g.parts[idx-1] == "" {
		g.parts[idx-1] = payloadPart
		g.got++
	}
	if g.got == g.total {
		var sb strings.Builder
		for _, p := range g.parts {
			sb.WriteString(p)
		}
		assembled = sb.String()
		delete(b.chunks, key)
		ready = true
	}
	b.chunkMu.Unlock()

	if ready {
		b.decodeBridgePayload(viewID, assembled)
	}
	return true
}

func (b *WebViewBridge) decodeBridgePayload(viewID int64, b64 string) {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return
	}
	var msg struct {
		T      string          `json:"t"`
		Name   string          `json:"name"`
		Method string          `json:"method"`
		ID     string          `json:"id"`
		Args   json.RawMessage `json:"args"`
		Data   string          `json:"data"`
		Origin string          `json:"origin"`
		Main   bool            `json:"main"`
		URL    string          `json:"url"`
	}
	if err := json.Unmarshal(raw, &msg); err != nil || b.host == nil {
		return
	}

	switch msg.T {
	case "call":
		args := msg.Args
		if len(args) == 0 {
			args = json.RawMessage("[]")
		}
		_ = b.host.SendWebViewEvent("call", viewID, map[string]any{
			"name": msg.Name, "method": msg.Method, "args": args,
		})
	case "message":
		_ = b.host.SendWebViewEvent("message", viewID, map[string]any{
			"name": msg.Name, "data": msg.Data, "origin": msg.Origin, "main": msg.Main,
		})
	case "request":
		method := msg.Method
		if method == "" {
			method = "GET"
		}
		_ = b.host.SendWebViewEvent("request", viewID, map[string]any{
			"id": msg.ID, "url": msg.URL, "method": method, "main": msg.Main,
		})
	}
}

// touchScript builds a DOM script synthesizing pointer/touch/mouse events at (x, y) CSS pixels.
func touchScript(action int, x, y float64) string {
	return fmt.Sprintf(`(function(){
  var x = %f, y = %f;
  var el = document.elementFromPoint(x, y) || document.body || document.documentElement;
  if (!el) return;
  var opts = { bubbles: true, cancelable: true, clientX: x, clientY: y, pageX: x, pageY: y, view: window };
  function pe(type, buttons) {
    if (typeof PointerEvent === 'function') el.dispatchEvent(new PointerEvent(type, Object.assign({}, opts, { pointerId: 1, pointerType: 'touch', isPrimary: true, buttons: buttons })));
  }
  function me(type, detail) { el.dispatchEvent(new MouseEvent(type, Object.assign({}, opts, { detail: detail, button: 0, buttons: type === 'mouseup' ? 0 : 1 }))); }
  function te(type) {
    if (typeof TouchEvent !== 'function' || typeof Touch !== 'function') return;
    var t = null;
    try { t = new Touch({ identifier: 1, target: el, clientX: x, clientY: y, pageX: x, pageY: y }); } catch (e) { return; }
    var list = type === 'touchend' ? [] : [t];
    el.dispatchEvent(new TouchEvent(type, { bubbles: true, cancelable: true, touches: list, targetTouches: list, changedTouches: [t] }));
  }
  switch (%d) {
    case 0: pe('pointerdown', 1); me('mousedown', 1); te('touchstart'); break;
    case 2: pe('pointermove', 1); me('mousemove', 0); te('touchmove'); break;
    case 1:
      pe('pointerup', 0); me('mouseup', 0); te('touchend');
      el.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, clientX: x, clientY: y, detail: 1, button: 0, view: window }));
      break;
    case 3: pe('pointercancel', 0); te('touchcancel'); break;
  }
})()`, x, y, action)
}

func floatField(raw json.RawMessage, key string) float64 {
	if len(raw) == 0 {
		return 0
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return 0
	}
	var f float64
	_ = json.Unmarshal(m[key], &f)
	return f
}

func intField(raw json.RawMessage, key string) int {
	if len(raw) == 0 {
		return 0
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return 0
	}
	var v int
	_ = json.Unmarshal(m[key], &v)
	return v
}

func stringField(raw json.RawMessage, key string) string {
	if len(raw) == 0 {
		return ""
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return ""
	}
	var s string
	_ = json.Unmarshal(m[key], &s)
	return s
}

func preloadScriptForView(viewID int64) string {
	return strings.ReplaceAll(webViewPreloadJS, "__VIEW_ID__", strconv.FormatInt(viewID, 10))
}

const installInterfaceJS = `
window.__yomiInstallInterface = function(name) {
  if (window[name]) return;
  window[name] = new Proxy({}, {
    get: function(_, prop) {
      if (typeof prop !== 'string') return undefined;
      if (prop === 'toString') return function() { return '[object Object]'; };
      if (prop === 'valueOf') return function() { return window[name]; };
      return function() {
        var args = [];
        for (var i = 0; i < arguments.length; i++) {
          var v = arguments[i];
          if (v === undefined) { args.push(null); }
          else if (typeof v === 'object' || typeof v === 'function') {
            try { args.push(JSON.stringify(v)); } catch (e) { args.push(String(v)); }
          } else { args.push(v); }
        }
        window.__yomiSend({ t: 'call', name: name, method: prop, args: args });
      };
    }
  });
};
`

const installListenerJS = `
window.__yomiInstallListener = function(name) {
  if (window[name]) return;
  var obj = { onmessage: null, onmessageerror: null };
  obj.postMessage = function(data) {
    var text = (typeof data === 'string') ? data : JSON.stringify(data);
    window.__yomiSend({
      t: 'message',
      name: name,
      data: text,
      origin: (location.origin && location.origin !== 'null') ? location.origin : String(location.href),
      main: (window === window.top)
    });
  };
  window[name] = obj;
};
`

const installScriptHelperJS = `
window.__yomiMatchRules = function(url, rules) {
  if (!rules || !rules.length) return true;
  for (var i = 0; i < rules.length; i++) {
    var r = rules[i];
    if (r === '*' || r === '<all_urls>') return true;
    var m = /^(https?|\*):\/\/([^\/?]+)?(\/.*)?$/.exec(r);
    if (!m) continue;
    try {
      var u = new URL(url);
      if (m[1] !== '*' && u.protocol !== m[1] + ':') continue;
      var hostPat = m[2] || '*';
      var hostname = u.hostname.toLowerCase();
      if (hostPat !== '*') {
        var bare = hostPat.indexOf('*.') === 0 ? hostPat.slice(2).toLowerCase() : hostPat.toLowerCase();
        if (!(hostname === bare || (hostPat.indexOf('*.') === 0 && hostname.endsWith('.' + bare)))) continue;
      }
      var pathPat = m[3] || '/*';
      var esc = pathPat.replace(/[.+?^${}()|[\]\\]/g, '\\$&').replace(/\*/g, '.*');
      if (!(new RegExp('^' + esc + '$')).test(u.pathname + u.search)) continue;
      return true;
    } catch (e) {}
  }
  return false;
};
window.__yomiInstallScripts = function(list) {
  window.__yomiDoneScripts = window.__yomiDoneScripts || {};
  if (!Array.isArray(list)) return;
  for (var i = 0; i < list.length; i++) {
    var s = list[i];
    if (window.__yomiDoneScripts[s.id]) continue;
    if (!window.__yomiMatchRules(location.href, s.rules)) continue;
    window.__yomiDoneScripts[s.id] = true;
    try { (0, eval)(s.script); } catch (e) { console.error('yomi addScript error:', e); }
  }
};
`

// webViewPreloadJS runs at document start in every frame of WebView windows before page scripts.
// It fetches the view's registered interfaces/listeners/scripts synchronously over the yomi-wv custom
// scheme, installs them, and hooks window.fetch for shouldInterceptRequest round-trips.
var webViewPreloadJS = `
(function() {
  if (window.__yomiBridgeInstalled) return;
  window.__yomiBridgeInstalled = true;
  var VIEW = __VIEW_ID__;
  var seq = 0;

  function emitLine(line) {
    if (window === window.top) {
      console.log(line);
    } else {
      try { window.top.postMessage({ __yomiConsoleRelay: line }, '*'); } catch (e) { console.log(line); }
    }
  }

  if (window === window.top) {
    window.addEventListener('message', function(ev) {
      if (ev.data && typeof ev.data.__yomiConsoleRelay === 'string') {
        console.log(ev.data.__yomiConsoleRelay);
      }
    });
  }

  window.__yomiSend = function(obj) {
    try {
      var raw = JSON.stringify(obj);
      var bytes = new TextEncoder().encode(raw);
      var bin = '';
      for (var i = 0; i < bytes.length; i++) bin += String.fromCharCode(bytes[i]);
      var b64 = btoa(bin);
      var cid = String(VIEW) + '-' + (Date.now().toString(36)) + '-' + (++seq);
      var parts = Math.max(1, Math.ceil(b64.length / ` + strconv.Itoa(bridgeChunkSize) + `));
      for (var p = 0; p < parts; p++) {
        var seg = b64.slice(p * ` + strconv.Itoa(bridgeChunkSize) + `, (p + 1) * ` + strconv.Itoa(bridgeChunkSize) + `);
        emitLine('` + bridgeConsolePrefix + `' + cid + ':' + (p + 1) + '/' + parts + ':' + seg);
      }
    } catch (e) {}
  };

` + installInterfaceJS + installListenerJS + installScriptHelperJS + `
  // ---- shouldInterceptRequest support (fetch) ----
  var origFetch = (typeof window.fetch === 'function') ? window.fetch.bind(window) : null;
  var pendingFetch = Object.create(null);
  var fetchSeq = 0;

  window.__yomiIntercepted = function(id, answer) {
    var entry = pendingFetch[id];
    if (!entry) return;
    delete pendingFetch[id];
    if (entry.timer) clearTimeout(entry.timer);
    entry.resolve(answer);
  };

  function buildResponse(answer) {
    if (answer == null) return null;
    if (answer.error) return new Response(new Uint8Array(0), { status: 200 });
    var st = Number(answer.status || 200);
    if (!(st >= 200 && st <= 599)) st = 200;
    var body = new Uint8Array(0);
    if (answer.body) {
      try {
        var bin = atob(answer.body);
        body = new Uint8Array(bin.length);
        for (var i = 0; i < bin.length; i++) body[i] = bin.charCodeAt(i);
      } catch (e) {}
    }
    return new Response(body, {
      status: st,
      statusText: String(answer.reason || ''),
      headers: answer.headers || {}
    });
  }

  function askIntercept(url, method) {
    return new Promise(function(resolve) {
      var id = String(VIEW) + '-req-' + (++fetchSeq) + '-' + Math.floor(Math.random() * 1e9);
      var timer = setTimeout(function() {
        if (pendingFetch[id]) {
          delete pendingFetch[id];
          resolve(null); // fail open to original fetch if host never answered
        }
      }, 20000);
      pendingFetch[id] = { resolve: resolve, timer: timer };
      window.__yomiSend({ t: 'request', id: id, url: url, method: method || 'GET', main: (window === window.top) });
    });
  }

  if (origFetch) {
    window.fetch = function(input, init) {
      var rawURL = (typeof input === 'string') ? input : (input && input.url ? input.url : String(input));
      var u;
      try { u = new URL(rawURL, location.href); } catch (e) { return origFetch(input, init); }
      if (u.protocol !== 'http:' && u.protocol !== 'https:') return origFetch(input, init);
      var method = (init && init.method) ? String(init.method).toUpperCase() : (input && input.method ? String(input.method).toUpperCase() : 'GET');
      return askIntercept(u.href, method).then(function(answer) {
        if (answer == null) return origFetch(input, init);
        var resp = buildResponse(answer);
        return resp !== null ? resp : origFetch(input, init);
      }, function() { return origFetch(input, init); });
    };
  }

  // Pull current registered interfaces/listeners/scripts synchronously from the Go bridge.
  try {
    var xhr = new XMLHttpRequest();
    xhr.open('GET', '` + bridgeConfigScheme + `://config/' + VIEW, false);
    xhr.send(null);
    if (xhr.status >= 200 && xhr.status < 300 && xhr.responseText) {
      var cfg = JSON.parse(xhr.responseText);
      var ifaces = cfg.interfaces || [];
      for (var i = 0; i < ifaces.length; i++) window.__yomiInstallInterface(ifaces[i]);
      var listeners = cfg.listeners || [];
      for (var j = 0; j < listeners.length; j++) window.__yomiInstallListener(listeners[j]);
      window.__yomiInstallScripts(cfg.scripts || []);
    }
  } catch (e) {}
})();
`

// parseSetCookie converts an OkHttp Cookie.toString() header value into a MyGo cookie.
func parseSetCookie(raw, fallbackURL string) (mygo.Cookie, bool) {
	parts := strings.Split(raw, ";")
	first := strings.TrimSpace(parts[0])
	eq := strings.IndexByte(first, '=')
	if eq <= 0 {
		return mygo.Cookie{}, false
	}
	ck := mygo.Cookie{
		Name:  first[:eq],
		Value: first[eq+1:],
		Path:  "/",
	}
	if u, err := url.Parse(fallbackURL); err == nil && u.Hostname() != "" {
		ck.Domain = u.Hostname()
	}
	for _, attr := range parts[1:] {
		attr = strings.TrimSpace(attr)
		low := strings.ToLower(attr)
		switch {
		case strings.HasPrefix(low, "domain="):
			d := strings.TrimSpace(attr[len("domain="):])
			if ck.Domain != "" && (strings.EqualFold(d, ck.Domain) || strings.HasSuffix(strings.ToLower(ck.Domain), strings.ToLower(d))) {
				ck.Domain = d
			}
		case strings.HasPrefix(low, "path="):
			if p := strings.TrimSpace(attr[len("path="):]); p != "" {
				ck.Path = p
			}
		case low == "secure":
			ck.Secure = true
		case low == "httponly":
			ck.HTTPOnly = true
		}
	}
	return ck, ck.Domain != ""
}

// formatSetCookie serializes a browser cookie into a Set-Cookie header value accepted by OkHttp Cookie.parse.
func formatSetCookie(targetURL string, ck mygo.Cookie) string {
	var b strings.Builder
	b.WriteString(ck.Name)
	b.WriteByte('=')
	b.WriteString(ck.Value)

	path := ck.Path
	if path == "" {
		path = "/"
	}
	b.WriteString("; Path=")
	b.WriteString(path)

	hostName := ""
	if u, err := url.Parse(targetURL); err == nil {
		hostName = strings.ToLower(u.Hostname())
	}
	if d := strings.TrimPrefix(strings.ToLower(ck.Domain), "."); d != "" && hostName != "" {
		// OkHttp rejects Domain attributes that do not domain-match the request URL.
		if hostName == d || strings.HasSuffix(hostName, "."+d) {
			b.WriteString("; Domain=")
			b.WriteString(ck.Domain)
		}
	}
	if !ck.Expires.IsZero() {
		b.WriteString("; Expires=")
		b.WriteString(ck.Expires.UTC().Format(time.RFC1123))
	}
	if ck.Secure {
		b.WriteString("; Secure")
	}
	if ck.HTTPOnly {
		b.WriteString("; HttpOnly")
	}
	return b.String()
}

// SyncCookiesToHost reads cookies for targetURL from MyGo's WebView cookie store and writes them to the host.
func (b *WebViewBridge) SyncCookiesToHost(ctx context.Context, targetURL, userAgent string) (int, error) {
	if b.host == nil || targetURL == "" {
		return 0, nil
	}
	list, err := mygo.Cookies.List(mygo.CookieFilter{URL: targetURL})
	if err != nil {
		return 0, err
	}

	rawCookies := make([]string, 0, len(list))
	for _, ck := range list {
		rawCookies = append(rawCookies, formatSetCookie(targetURL, ck))
	}

	if err := b.host.SetCookies(ctx, targetURL, rawCookies); err != nil {
		return 0, err
	}
	if userAgent != "" {
		_ = b.host.SetUserAgent(ctx, targetURL, userAgent)
	}
	return len(rawCookies), nil
}
