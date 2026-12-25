//go:build !linux

package gui

import "github.com/egoist/mygo"

// loadPageWithHeaders falls back to LoadURL on platforms without the WebKitGTK loader.
func loadPageWithHeaders(p *mygo.Page, rawURL string, headers map[string]string) error {
	if p == nil {
		return nil
	}
	_ = headers
	return p.LoadURL(rawURL)
}
