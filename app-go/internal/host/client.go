package host

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Client manages the NanoYomi JVM extension host subprocess over UTF-8 NDJSON stdin/stdout.
type Client struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	writeMu sync.Mutex

	nextID         atomic.Int64
	nextProgressID atomic.Int64

	pendingMu sync.Mutex
	pending   map[int64]chan rpcResponse

	progMu   sync.Mutex
	progress map[string]func(pct int)

	wvMu      sync.RWMutex
	onWebView func(WebViewCommand)

	closed    chan struct{}
	closeErr  error
	closeOnce sync.Once
}

type rpcResponse struct {
	Result json.RawMessage
	Err    error
}

type wireEnvelope struct {
	ID        *int64          `json:"id,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     string          `json:"error,omitempty"`
	Challenge *ChallengeInfo  `json:"challenge,omitempty"`
	Progress  json.RawMessage `json:"progress,omitempty"`
	Pct       int             `json:"pct,omitempty"`
	WV        string          `json:"wv,omitempty"`
	View      int64           `json:"view,omitempty"`
	URL       string          `json:"url,omitempty"`
	Script    string          `json:"script,omitempty"`
	Cb        int64           `json:"cb,omitempty"`
	Cookies   []string        `json:"cookies,omitempty"`
}

// Start launches the JVM host binary with hostDataDir as args[0] and NANO_HOST_DATA.
func Start(launcherPath, hostDataDir string) (*Client, error) {
	if launcherPath == "" {
		return nil, errors.New("host launcher path is empty")
	}

	cmd := exec.Command(launcherPath, hostDataDir)
	cmd.Env = append(os.Environ(), "NANO_HOST_DATA="+hostDataDir)
	cmd.Stderr = os.Stderr

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("host stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("host stdout pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start host %q: %w", launcherPath, err)
	}

	c := &Client{
		cmd:      cmd,
		stdin:    stdin,
		pending:  make(map[int64]chan rpcResponse),
		progress: make(map[string]func(int)),
		closed:   make(chan struct{}),
	}

	go c.readLoop(stdout)
	return c, nil
}

// OnWebView registers a handler for host-initiated WebView commands (present/unpresent/cookies/eval).
func (c *Client) OnWebView(fn func(WebViewCommand)) {
	c.wvMu.Lock()
	c.onWebView = fn
	c.wvMu.Unlock()
}

// SendWebViewEvent sends a GUI -> Host event on the "wvEvent" channel without expecting an RPC response.
func (c *Client) SendWebViewEvent(event string, view int64, extra map[string]any) error {
	payload := make(map[string]any, len(extra)+2)
	for k, v := range extra {
		payload[k] = v
	}
	payload["wvEvent"] = event
	payload["view"] = view
	return c.writeJSON(payload)
}

// Close closes stdin so the JVM host drains in-flight requests (up to 10s) and exits cleanly.
func (c *Client) Close() error {
	var err error
	c.closeOnce.Do(func() {
		c.writeMu.Lock()
		_ = c.stdin.Close()
		c.writeMu.Unlock()

		done := make(chan error, 1)
		go func() {
			done <- c.cmd.Wait()
		}()

		select {
		case err = <-done:
		case <-time.After(11 * time.Second):
			_ = c.cmd.Process.Kill()
			err = <-done
		}
	})
	return err
}

func (c *Client) readLoop(r io.Reader) {
	scanner := bufio.NewScanner(r)
	// Host responses (e.g., long chapter lists or filters) can be several megabytes.
	scanner.Buffer(make([]byte, 64*1024), 32*1024*1024)

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}

		var env wireEnvelope
		if err := json.Unmarshal(line, &env); err != nil {
			continue
		}

		switch {
		case env.WV != "":
			c.wvMu.RLock()
			handler := c.onWebView
			c.wvMu.RUnlock()
			if handler != nil {
				rawCopy := append(json.RawMessage(nil), line...)
				handler(WebViewCommand{
					Op:      env.WV,
					View:    env.View,
					URL:     env.URL,
					Script:  env.Script,
					Cb:      env.Cb,
					Cookies: env.Cookies,
					Raw:     rawCopy,
				})
			}

		case len(env.Progress) > 0:
			// Host sends progress as the Long token we supplied, so normalize number/string forms to match.
			token := strings.Trim(string(env.Progress), "\"")
			c.progMu.Lock()
			cb := c.progress[token]
			c.progMu.Unlock()
			if cb != nil {
				cb(env.Pct)
			}

		case env.ID != nil:
			c.pendingMu.Lock()
			ch, ok := c.pending[*env.ID]
			if ok {
				delete(c.pending, *env.ID)
			}
			c.pendingMu.Unlock()

			if ok {
				var resp rpcResponse
				if env.Error != "" {
					if env.Challenge != nil {
						resp.Err = &CloudflareChallengeError{
							Message:   env.Error,
							Challenge: *env.Challenge,
						}
					} else {
						resp.Err = errors.New(env.Error)
					}
				} else {
					resp.Result = env.Result
				}
				ch <- resp
			}
		}
	}

	c.closeErr = scanner.Err()
	if c.closeErr == nil {
		c.closeErr = io.EOF
	}
	close(c.closed)

	c.pendingMu.Lock()
	for id, ch := range c.pending {
		ch <- rpcResponse{Err: fmt.Errorf("host disconnected: %w", c.closeErr)}
		delete(c.pending, id)
	}
	c.pendingMu.Unlock()
}

func (c *Client) writeJSON(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	data = append(data, '\n')

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = c.stdin.Write(data)
	return err
}

func (c *Client) call(ctx context.Context, op string, params map[string]any, out any) error {
	id := c.nextID.Add(1)
	req := make(map[string]any, len(params)+2)
	for k, v := range params {
		req[k] = v
	}
	req["id"] = id
	req["op"] = op

	ch := make(chan rpcResponse, 1)
	c.pendingMu.Lock()
	select {
	case <-c.closed:
		c.pendingMu.Unlock()
		return fmt.Errorf("host closed: %w", c.closeErr)
	default:
		c.pending[id] = ch
	}
	c.pendingMu.Unlock()

	if err := c.writeJSON(req); err != nil {
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
		return err
	}

	select {
	case <-ctx.Done():
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
		return ctx.Err()
	case resp := <-ch:
		if resp.Err != nil {
			return resp.Err
		}
		if out == nil || len(resp.Result) == 0 {
			return nil
		}
		return json.Unmarshal(resp.Result, out)
	}
}

// --- 17 Host.handle() RPC endpoints ---

func (c *Client) Inspect(ctx context.Context, jarPath string) (InspectResult, error) {
	var res InspectResult
	err := c.call(ctx, "inspect", map[string]any{"jar": jarPath}, &res)
	return res, err
}

func (c *Client) Load(ctx context.Context, jarPath, signingKey string) ([]SourceInfo, error) {
	var res []SourceInfo
	err := c.call(ctx, "load", map[string]any{
		"jar":        jarPath,
		"signingKey": signingKey,
	}, &res)
	return res, err
}

func (c *Client) Popular(ctx context.Context, sourceID int64, page int) (MangaPage, error) {
	var res MangaPage
	err := c.call(ctx, "popular", map[string]any{
		"source": sourceID,
		"page":   page,
	}, &res)
	return res, err
}

func (c *Client) Latest(ctx context.Context, sourceID int64, page int) (MangaPage, error) {
	var res MangaPage
	err := c.call(ctx, "latest", map[string]any{
		"source": sourceID,
		"page":   page,
	}, &res)
	return res, err
}

func (c *Client) Filters(ctx context.Context, sourceID int64) (json.RawMessage, error) {
	var res json.RawMessage
	err := c.call(ctx, "filters", map[string]any{"source": sourceID}, &res)
	return res, err
}

func (c *Client) Search(ctx context.Context, sourceID int64, page int, query string, filters any) (MangaPage, error) {
	params := map[string]any{
		"source": sourceID,
		"page":   page,
		"query":  query,
	}
	if filters != nil {
		params["filters"] = filters
	}
	var res MangaPage
	err := c.call(ctx, "search", params, &res)
	return res, err
}

func (c *Client) Update(ctx context.Context, sourceID int64, manga Manga, chapters []Chapter, needsDetails, needsChapters bool) (UpdateResult, error) {
	var res UpdateResult
	if chapters == nil {
		chapters = []Chapter{}
	}
	err := c.call(ctx, "update", map[string]any{
		"source":        sourceID,
		"manga":         manga,
		"chapters":      chapters,
		"needsDetails":  needsDetails,
		"needsChapters": needsChapters,
	}, &res)
	return res, err
}

func (c *Client) MangaURL(ctx context.Context, sourceID int64, manga Manga) (string, error) {
	var res string
	err := c.call(ctx, "mangaUrl", map[string]any{
		"source": sourceID,
		"manga":  manga,
	}, &res)
	return res, err
}

func (c *Client) ChapterURL(ctx context.Context, sourceID int64, chapter Chapter) (string, error) {
	var res string
	err := c.call(ctx, "chapterUrl", map[string]any{
		"source":  sourceID,
		"chapter": chapter,
	}, &res)
	return res, err
}

func (c *Client) Pages(ctx context.Context, sourceID int64, chapter Chapter) ([]Page, error) {
	var res []Page
	err := c.call(ctx, "pages", map[string]any{
		"source":  sourceID,
		"chapter": chapter,
	}, &res)
	return res, err
}

// Download fetches an image via the source's OkHttp client and returns the temporary file path.
func (c *Client) Download(ctx context.Context, sourceID int64, page *Page, rawURL string, onProgress func(pct int)) (string, error) {
	params := map[string]any{"source": sourceID}
	if page != nil {
		params["page"] = page
	} else {
		params["url"] = rawURL
	}

	var token string
	if onProgress != nil {
		// Main.kt parses progress with .long and echoes it back as a JSON number.
		tokenNum := c.nextProgressID.Add(1)
		token = strconv.FormatInt(tokenNum, 10)
		params["progress"] = tokenNum
		c.progMu.Lock()
		c.progress[token] = onProgress
		c.progMu.Unlock()
		defer func() {
			c.progMu.Lock()
			delete(c.progress, token)
			c.progMu.Unlock()
		}()
	}

	var raw json.RawMessage
	if err := c.call(ctx, "download", params, &raw); err != nil {
		return "", err
	}
	// Support either string path or {"path": "..."} response shape.
	var asStr string
	if err := json.Unmarshal(raw, &asStr); err == nil && asStr != "" {
		return asStr, nil
	}
	var asObj DownloadResult
	if err := json.Unmarshal(raw, &asObj); err == nil && asObj.Path != "" {
		return asObj.Path, nil
	}
	return "", fmt.Errorf("unexpected download result: %s", string(raw))
}

// SetCookies passes Set-Cookie header strings (e.g. "name=value; Path=/; HttpOnly") to Main.kt's HostCookieJar.
func (c *Client) SetCookies(ctx context.Context, targetURL string, cookies []string) error {
	if cookies == nil {
		cookies = []string{}
	}
	return c.call(ctx, "setCookies", map[string]any{
		"url":     targetURL,
		"cookies": cookies,
	}, nil)
}

func (c *Client) SetUserAgent(ctx context.Context, targetURL, userAgent string) error {
	return c.call(ctx, "setUserAgent", map[string]any{
		"url":       targetURL,
		"userAgent": userAgent,
	}, nil)
}

func (c *Client) BrowserOnly(ctx context.Context, targetURL string) error {
	return c.call(ctx, "browserOnly", map[string]any{"url": targetURL}, nil)
}

func (c *Client) Settings(ctx context.Context, sourceID int64) (json.RawMessage, error) {
	var res json.RawMessage
	err := c.call(ctx, "settings", map[string]any{"source": sourceID}, &res)
	return res, err
}

func (c *Client) SetSetting(ctx context.Context, sourceID int64, key string, value any) error {
	return c.call(ctx, "setSetting", map[string]any{
		"source": sourceID,
		"key":    key,
		"value":  value,
	}, nil)
}

func (c *Client) Cookies(ctx context.Context, targetURL string) ([]string, error) {
	var res []string
	err := c.call(ctx, "cookies", map[string]any{"url": targetURL}, &res)
	return res, err
}
