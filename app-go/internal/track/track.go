package track

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// Provider identifies an external manga tracking service.
type Provider string

const (
	ProviderAniList      Provider = "anilist"
	ProviderMyAnimeList  Provider = "mal"
	ProviderKitsu        Provider = "kitsu"
	ProviderMangaUpdates Provider = "mangaupdates"
	ProviderMangaBaka    Provider = "mangabaka"
)

// SearchResult represents a remote manga matched on a tracker service.
type SearchResult struct {
	RemoteID int64
	Title    string
	TotalCh  int
	Status   string
}

// AniListClient performs GraphQL manga search and progress updates against AniList.
type AniListClient struct {
	Endpoint string
	Token    string
	HTTP     *http.Client
}

func NewAniListClient(token string) *AniListClient {
	return &AniListClient{
		Endpoint: "https://graphql.anilist.co",
		Token:    token,
		HTTP:     &http.Client{Timeout: 20 * time.Second},
	}
}

// Search queries AniList for manga matching title.
func (c *AniListClient) Search(ctx context.Context, title string) ([]SearchResult, error) {
	const q = `query ($search: String) { Page(perPage: 10) { media(search: $search, type: MANGA) { id title { romaji native english } chapters status } } }`

	var resp struct {
		Data struct {
			Page struct {
				Media []struct {
					ID       int64  `json:"id"`
					Chapters int    `json:"chapters"`
					Status   string `json:"status"`
					Title    struct {
						Romaji  string `json:"romaji"`
						Native  string `json:"native"`
						English string `json:"english"`
					} `json:"title"`
				} `json:"media"`
			} `json:"Page"`
		} `json:"data"`
	}

	if err := c.doGraphQL(ctx, q, map[string]any{"search": title}, &resp); err != nil {
		return nil, err
	}

	out := make([]SearchResult, 0, len(resp.Data.Page.Media))
	for _, m := range resp.Data.Page.Media {
		name := m.Title.Romaji
		if name == "" {
			name = m.Title.English
		}
		if name == "" {
			name = m.Title.Native
		}
		out = append(out, SearchResult{
			RemoteID: m.ID,
			Title:    name,
			TotalCh:  m.Chapters,
			Status:   m.Status,
		})
	}
	return out, nil
}

// UpdateProgress updates a tracked manga's progress and score on AniList.
func (c *AniListClient) UpdateProgress(ctx context.Context, mediaID int64, progress int, score float64) error {
	if c.Token == "" {
		return fmt.Errorf("anilist access token is required")
	}
	const mutation = `mutation ($mediaId: Int, $progress: Int, $score: Float) { SaveMediaListEntry(mediaId: $mediaId, progress: $progress, score: $score) { id progress } }`
	return c.doGraphQL(ctx, mutation, map[string]any{
		"mediaId":  mediaID,
		"progress": progress,
		"score":    score,
	}, nil)
}

func (c *AniListClient) doGraphQL(ctx context.Context, query string, vars map[string]any, out any) error {
	body, err := json.Marshal(map[string]any{
		"query":     query,
		"variables": vars,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("anilist graphql HTTP %d", resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
