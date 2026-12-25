package gui

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/tszlznl/nanoyomi-mygo/internal/host"
	"github.com/tszlznl/nanoyomi-mygo/internal/store"
	"github.com/tszlznl/nanoyomi-mygo/internal/track"
)

func anilistMediaKey(seriesID int64) string {
	return fmt.Sprintf("anilist_media_%d", seriesID)
}

// completedChapterProgress computes the chapter count to report to AniList:
// the highest completed chapter number (floored to an integer), or the count of completed
// chapters when chapter numbers are unknown/non-positive.
func completedChapterProgress(chapters []host.Chapter, prog map[string]store.ProgressRecord) int {
	maxCh := 0
	completedCount := 0
	for _, ch := range chapters {
		p, ok := prog[ch.URL]
		if !ok || !p.Completed {
			continue
		}
		completedCount++
		if n := int(math.Floor(ch.ChapterNumber)); n > maxCh {
			maxCh = n
		}
	}
	if maxCh > 0 {
		return maxCh
	}
	return completedCount
}

// syncAniListManual binds the active series to an AniList entry (searching by title on first use)
// and pushes the local completed chapter progress via SaveMediaListEntry.
func (a *App) syncAniListManual(c *ui.Context) {
	token := a.AniListTokenInput.Peek()
	if token == "" {
		token = a.DB.GetSetting("anilist_token", "")
	}
	if token == "" {
		c.Toast("Save an AniList token in Settings -> Accounts & sync first")
		return
	}
	rec := a.ActiveSeries.Peek()
	prog := a.ActiveProgress.Peek()
	targetProgress := completedChapterProgress(rec.Chapters, prog)
	title := rec.Title
	seriesID := rec.ID

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		client := track.NewAniListClient(token)

		mediaID, _ := strconv.ParseInt(a.DB.GetSetting(anilistMediaKey(seriesID), "0"), 10, 64)
		if mediaID <= 0 {
			results, err := client.Search(ctx, title)
			if err != nil {
				c.Post(func() { a.ErrorMsg.Set("AniList search failed: " + err.Error()) })
				return
			}
			if len(results) == 0 {
				c.Post(func() { a.ErrorMsg.Set("AniList match not found: " + title) })
				return
			}
			mediaID = results[0].RemoteID
		}

		if err := client.UpdateProgress(ctx, mediaID, targetProgress, 0); err != nil {
			c.Post(func() { a.ErrorMsg.Set("AniList sync failed: " + err.Error()) })
			return
		}
		_ = a.DB.SetSetting(anilistMediaKey(seriesID), strconv.FormatInt(mediaID, 10))
		c.Post(func() {
			a.StatusMsg.Set(fmt.Sprintf("AniList synced · ch. %d", targetProgress))
			c.Toast("Progress synced to AniList: " + title)
		})
	}()
}

// maybeAutoTrackAniList updates AniList progress after finishing a chapter when the user has
// already bound this series to an AniList media ID (via manual sync) and configured a token.
func (a *App) maybeAutoTrackAniList(rec store.SeriesRecord) {
	token := a.DB.GetSetting("anilist_token", "")
	if token == "" {
		return
	}
	mediaID, _ := strconv.ParseInt(a.DB.GetSetting(anilistMediaKey(rec.ID), "0"), 10, 64)
	if mediaID <= 0 {
		return
	}
	prog, err := a.DB.GetProgress(rec.ID)
	if err != nil {
		return
	}
	p := completedChapterProgress(rec.Chapters, prog)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = track.NewAniListClient(token).UpdateProgress(ctx, mediaID, p, 0)
}
