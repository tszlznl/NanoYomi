package gui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

const maxCoverBitmaps = 240

type coverCache struct {
	mu      sync.Mutex
	sigs    map[string]*ui.Signal[*ui.Bitmap]
	bitmaps map[string]*ui.Bitmap
	lru     []string
	loaded  map[string]bool
	pending map[string]bool
	sem     chan struct{}
	dir     string
	post    func(func())
}

func (a *App) initCoverCache() {
	dir := filepath.Join(a.Paths.CacheDir, "covers")
	_ = os.MkdirAll(dir, 0o755)
	a.covers = &coverCache{
		sigs:    make(map[string]*ui.Signal[*ui.Bitmap]),
		bitmaps: make(map[string]*ui.Bitmap),
		loaded:  make(map[string]bool),
		pending: make(map[string]bool),
		sem:     make(chan struct{}, 4),
		dir:     dir,
	}
}

func coverDiskName(url string) string {
	sum := sha256.Sum256([]byte(url))
	return hex.EncodeToString(sum[:16]) + ".img"
}

// coverSignal returns a stable signal for url and schedules its load on first access.
func (a *App) coverSignal(sourceID int64, url string) *ui.Signal[*ui.Bitmap] {
	cc := a.covers
	if cc == nil || url == "" {
		return ui.NewSignalFunc[*ui.Bitmap](nil, nil)
	}
	cc.mu.Lock()
	sig := cc.sigs[url]
	if sig == nil {
		sig = ui.NewSignalFunc[*ui.Bitmap](nil, nil)
		cc.sigs[url] = sig
	}
	needLoad := !cc.loaded[url] && !cc.pending[url]
	if needLoad {
		cc.pending[url] = true
	}
	cc.mu.Unlock()
	if needLoad {
		go a.loadCoverAsync(sourceID, url, sig)
	}
	return sig
}

func (cc *coverCache) memGet(url string) *ui.Bitmap {
	cc.mu.Lock()
	defer cc.mu.Unlock()
	return cc.bitmaps[url]
}

func (cc *coverCache) memPut(url string, bm *ui.Bitmap) {
	cc.mu.Lock()
	defer cc.mu.Unlock()
	if _, ok := cc.bitmaps[url]; ok {
		for i, k := range cc.lru {
			if k == url {
				cc.lru = append(cc.lru[:i], cc.lru[i+1:]...)
				break
			}
		}
	}
	cc.bitmaps[url] = bm
	cc.lru = append(cc.lru, url)
	for len(cc.lru) > maxCoverBitmaps {
		v := cc.lru[0]
		cc.lru = cc.lru[1:]
		delete(cc.bitmaps, v)
	}
}

func (a *App) loadCoverAsync(sourceID int64, url string, sig *ui.Signal[*ui.Bitmap]) {
	cc := a.covers
	diskPath := filepath.Join(cc.dir, coverDiskName(url))

	finish := func(bm *ui.Bitmap) {
		if bm != nil {
			cc.memPut(url, bm)
		}
		apply := func() {
			cc.mu.Lock()
			if bm != nil {
				cc.loaded[url] = true
			}
			cc.pending[url] = false
			cc.mu.Unlock()
			if bm != nil {
				sig.Set(bm)
			}
		}
		if cc.post != nil {
			cc.post(apply)
		} else {
			apply()
		}
	}

	if bm := cc.memGet(url); bm != nil {
		finish(bm)
		return
	}
	if data, err := os.ReadFile(diskPath); err == nil && len(data) > 0 {
		if bm, err := ui.DecodeBitmap(data); err == nil {
			finish(bm)
			return
		}
	}

	if a.Host == nil {
		finish(nil)
		return
	}
	var data []byte
	for attempt := 0; attempt < 3; attempt++ {
		cc.sem <- struct{}{}
		tmpPath, err := a.Host.Download(context.Background(), sourceID, nil, url, nil)
		<-cc.sem
		if err == nil {
			defer func() { _ = os.Remove(tmpPath) }()
			data, err = os.ReadFile(tmpPath)
			if err == nil && len(data) > 0 {
				if bm, derr := ui.DecodeBitmap(data); derr == nil {
					_ = os.WriteFile(diskPath, data, 0o644)
					finish(bm)
					return
				}
			}
		}
		if attempt < 2 {
			time.Sleep(time.Duration(300*(attempt+1)) * time.Millisecond)
		}
	}
	finish(nil)
}
