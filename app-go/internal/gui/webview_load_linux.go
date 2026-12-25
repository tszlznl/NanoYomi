//go:build linux

package gui

import (
	"errors"
	"strings"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
)

type webkitLoadFuncs struct {
	uriReqNew        func(string) uintptr
	uriReqGetHeaders func(uintptr) uintptr
	webViewLoadReq   func(uintptr, uintptr)
	soupHdrsReplace  func(uintptr, string, string)
	gObjectUnref     func(uintptr)
}

var (
	wkLoadOnce sync.Once
	wkLoadFns  webkitLoadFuncs
	wkLoadErr  error
)

func initWebkitLoadFuncs() {
	wk, err := purego.Dlopen("libwebkitgtk-6.0.so.4", purego.RTLD_NOW)
	if err != nil {
		wkLoadErr = err
		return
	}
	soup, err := purego.Dlopen("libsoup-3.0.so.0", purego.RTLD_NOW)
	if err != nil {
		wkLoadErr = err
		return
	}
	gobj, err := purego.Dlopen("libgobject-2.0.so.0", purego.RTLD_NOW)
	if err != nil {
		wkLoadErr = err
		return
	}
	// Must use the exact WebKit library MyGo loaded (6.0); loading 4.1 registers a
	// second copy of GTypes like WebKitURIRequest and breaks g_once_init.
	purego.RegisterLibFunc(&wkLoadFns.uriReqNew, wk, "webkit_uri_request_new")
	purego.RegisterLibFunc(&wkLoadFns.uriReqGetHeaders, wk, "webkit_uri_request_get_http_headers")
	purego.RegisterLibFunc(&wkLoadFns.webViewLoadReq, wk, "webkit_web_view_load_request")
	purego.RegisterLibFunc(&wkLoadFns.soupHdrsReplace, soup, "soup_message_headers_replace")
	purego.RegisterLibFunc(&wkLoadFns.gObjectUnref, gobj, "g_object_unref")
}

func validHTTPHeader(name, value string) bool {
	if name == "" || strings.ContainsAny(name, "\r\n\x00 ") {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || strings.ContainsRune("!#$%&'*+-.^_`|~", rune(c))
		if !ok {
			return false
		}
	}
	return !strings.ContainsAny(value, "\r\n\x00")
}

// loadPageWithHeaders loads rawURL with additional HTTP headers on the main resource
// request via native WebKitURIRequest + libsoup, keeping the real http(s) page origin.
func loadPageWithHeaders(p *mygo.Page, rawURL string, headers map[string]string) error {
	if p == nil || rawURL == "" {
		return errors.New("nil page or empty url")
	}
	wkLoadOnce.Do(initWebkitLoadFuncs)
	if wkLoadErr != nil {
		return wkLoadErr
	}
	mygo.RunOnMain(func() {
		h := p.NativeHandle()
		if h == 0 {
			return
		}
		req := wkLoadFns.uriReqNew(rawURL)
		if req == 0 {
			_ = p.LoadURL(rawURL)
			return
		}
		hdrs := wkLoadFns.uriReqGetHeaders(req)
		if hdrs != 0 {
			for k, v := range headers {
				if validHTTPHeader(k, v) {
					wkLoadFns.soupHdrsReplace(hdrs, k, v)
				}
			}
		}
		wkLoadFns.webViewLoadReq(h, req)
		wkLoadFns.gObjectUnref(req)
	})
	return nil
}
