package host

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// ChallengeInfo is returned when the host encounters a CloudflareChallengeException.
type ChallengeInfo struct {
	URL       string `json:"url"`
	UserAgent string `json:"userAgent"`
}

// CloudflareChallengeError wraps a host error that requires browser verification.
type CloudflareChallengeError struct {
	Message   string
	Challenge ChallengeInfo
}

func (e *CloudflareChallengeError) Error() string {
	return fmt.Sprintf("cloudflare challenge for %s: %s", e.Challenge.URL, e.Message)
}

// InspectResult describes a verified extension JAR before loading.
// Field names match Main.kt's inspect op (key/pkg/name/version).
type InspectResult struct {
	Package    string `json:"pkg"`
	Name       string `json:"name"`
	Version    string `json:"version"`
	SigningKey string `json:"key"`
}

// SourceInfo describes a Mihon/Tachiyomi source exposed by a loaded extension.
type SourceInfo struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	Lang           string `json:"lang"`
	BaseURL        string `json:"baseUrl,omitempty"`
	SupportsLatest bool   `json:"supportsLatest"`
	NSFW           bool   `json:"nsfw,omitempty"`
}

// UnmarshalJSON accepts Source.toJson() on the JVM, which serializes SManga source id as a string (id.toString()).
func (s *SourceInfo) UnmarshalJSON(data []byte) error {
	type alias SourceInfo
	var aux struct {
		ID json.RawMessage `json:"id"`
		*alias
	}
	aux.alias = (*alias)(s)
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	s.ID = 0
	raw := bytes.TrimSpace(aux.ID)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	if raw[0] == '"' {
		var strID string
		if err := json.Unmarshal(raw, &strID); err != nil {
			return err
		}
		id, err := strconv.ParseInt(strID, 10, 64)
		s.ID = id
		return err
	}
	return json.Unmarshal(raw, &s.ID)
}

// GenreList mirrors SManga.genre on the JVM host, which is a single comma-separated String? rather than a list.
type GenreList []string

func (g GenreList) MarshalJSON() ([]byte, error) {
	return json.Marshal(strings.Join(g, ", "))
}

func (g *GenreList) UnmarshalJSON(data []byte) error {
	raw := bytes.TrimSpace(data)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		*g = nil
		return nil
	}
	if raw[0] == '[' {
		var list []string
		if err := json.Unmarshal(raw, &list); err != nil {
			return err
		}
		*g = GenreList(list)
		return nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return err
	}
	var list []string
	for _, part := range strings.Split(s, ",") {
		if t := strings.TrimSpace(part); t != "" {
			list = append(list, t)
		}
	}
	*g = GenreList(list)
	return nil
}

// Manga represents a series returned by popular/latest/search/update.
type Manga struct {
	URL            string         `json:"url"`
	Title          string         `json:"title"`
	Artist         string         `json:"artist,omitempty"`
	Author         string         `json:"author,omitempty"`
	Description    string         `json:"description,omitempty"`
	Genre          GenreList      `json:"genre,omitempty"`
	Status         int            `json:"status,omitempty"`
	ThumbnailURL   string         `json:"thumbnailUrl,omitempty"`
	Initialized    bool           `json:"initialized,omitempty"`
	UpdateStrategy string         `json:"updateStrategy,omitempty"`
	Memo           map[string]any `json:"memo,omitempty"`
}

// MangaPage is a paginated list of manga from a source.
type MangaPage struct {
	Mangas      []Manga `json:"mangas"`
	HasNextPage bool    `json:"hasNextPage"`
}

// Chapter represents a chapter belonging to a manga.
type Chapter struct {
	URL           string  `json:"url"`
	Name          string  `json:"name"`
	DateUpload    int64   `json:"dateUpload,omitempty"`
	ChapterNumber float64 `json:"chapterNumber,omitempty"`
	Scanlator     string  `json:"scanlator,omitempty"`
}

// UpdateResult is returned by the "update" op.
type UpdateResult struct {
	Manga    *Manga    `json:"manga,omitempty"`
	Chapters []Chapter `json:"chapters,omitempty"`
	SiteURL  string    `json:"siteUrl,omitempty"`
}

// Page represents a single image page within a chapter.
type Page struct {
	Index    int    `json:"index"`
	URL      string `json:"url,omitempty"`
	ImageURL string `json:"imageUrl,omitempty"`
}

// DownloadResult returns the temporary file path written by the host's OkHttp client.
type DownloadResult struct {
	Path string `json:"path"`
}

// WebViewCommand is a host-initiated message on the "wv" channel.
type WebViewCommand struct {
	Op      string          `json:"wv"`
	View    int64           `json:"view"`
	URL     string          `json:"url,omitempty"`
	Script  string          `json:"script,omitempty"`
	Cb      int64           `json:"cb,omitempty"`
	Cookies []string        `json:"cookies,omitempty"`
	Raw     json.RawMessage `json:"-"`
}
