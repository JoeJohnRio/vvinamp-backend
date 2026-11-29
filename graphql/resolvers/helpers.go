package resolvers

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"vvinamp/graphql/model"
	"vvinamp/internal/pkg/session"
	youtubeService "vvinamp/internal/services/youtube"
	dbModel "vvinamp/model"
	"vvinamp/package/search"
	"vvinamp/package/streaming"
)

// convertToSearchItems converts search results to GraphQL models
func convertToSearchItems(
	tracks []*search.TrackWithDetails,
	albums []*search.AlbumWithArtist,
	artists []*dbModel.Artist,
	playlists []*dbModel.Playlist,
	podcastEpisodes []*dbModel.PodcastEpisode,
	podcastSeries []*dbModel.PodcastSeries,
) []model.SearchItem {
	var items []model.SearchItem

	for _, t := range tracks {
		items = append(items, &model.Track{
			ID:            t.ID.String(),
			Title:         t.Title,
			Duration:      t.Duration,
			StreamCount:   t.StreamCount,
			AudioFileURL:  t.AudioFileURL,
			AlbumCoverURL: t.AlbumCoverURL,
			ArtistName:    t.ArtistName,
			Explicit:      t.Explicit,
			Lyrics: func() *string {
				if t.Lyrics == "" {
					return nil
				}
				return &t.Lyrics
			}(),
			ReleaseDate:            t.ReleaseDate,
			ArtistBio:              t.ArtistBio,
			ArtistProfileImageURL:  t.ArtistProfileImage,
			ArtistMonthlyListeners: t.ArtistMonthlyListeners,
			YoutubeID:              t.YoutubeID,
		})
	}

	for _, a := range albums {
		var artistModel *model.Artist
		if a.Artist != nil {
			artistModel = &model.Artist{
				ID:               a.Artist.ID,
				Name:             a.Artist.Name,
				Bio:              a.Artist.Bio,
				ProfileImage:     a.Artist.ProfileImage,
				Verified:         a.Artist.Verified,
				MonthlyListeners: int(a.Artist.MonthlyListeners),
			}
		}
		items = append(items, &model.Album{
			ID:          a.ID.String(),
			Title:       a.Title,
			Artist:      artistModel,
			ReleaseDate: a.ReleaseDate,
			CoverArt: func() *string {
				if a.CoverArt == "" {
					return nil
				}
				return &a.CoverArt
			}(),
		})
	}

	for _, a := range artists {
		items = append(items, &model.Artist{
			ID:               a.ID,
			Name:             a.Name,
			Bio:              a.Bio,
			ProfileImage:     a.ProfileImage,
			Verified:         a.Verified,
			MonthlyListeners: int(a.MonthlyListeners),
		})
	}

	for _, p := range playlists {
		items = append(items, &model.Playlist{
			ID:         p.ID,
			Title:      p.Title,
			IsPublic:   p.IsPublic,
			CoverImage: p.CoverImage,
		})
	}

	for _, e := range podcastEpisodes {
		items = append(items, &model.PodcastEpisode{
			ID:            e.ID,
			Title:         e.Title,
			EpisodeNumber: e.EpisodeNumber,
			SeasonNumber:  e.SeasonNumber,
			Description:   e.Description,
			ReleaseDate:   formatTime(e.ReleaseDate),
			Duration:      e.Duration,
			AudioFileURL:  e.AudioFileURL,
			CoverArt:      e.CoverArt,
		})
	}

	for _, s := range podcastSeries {
		items = append(items, &model.PodcastSeries{
			ID:          s.ID,
			Title:       s.Title,
			Description: s.Description,
			CoverArt:    s.CoverArt,
			Publisher:   s.Publisher,
		})
	}

	return items
}

func formatTime(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(time.RFC3339)
	return &s
}

func encodeCursor(offset int) string {
	return base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf("cursor:%d", offset)))
}

func decodeCursor(cursor string) (int, error) {
	decoded, err := base64.StdEncoding.DecodeString(cursor)
	if err != nil {
		return 0, err
	}
	var offset int
	_, err = fmt.Sscanf(string(decoded), "cursor:%d", &offset)
	return offset, err
}

func intPtr(v int) *int       { return &v }
func strPtr(v string) *string { return &v }

func ptr[T any](v T) *T { return &v }

func convertDownloadTask(task *youtubeService.DownloadTask) *model.DownloadTask {
	return &model.DownloadTask{
		ID:         task.ID,
		Title:      strPtr(task.Title),
		YoutubeURL: task.YoutubeURL,
		Status:     task.Status,
		Progress:   task.Progress,
		FilePath:   strPtr(task.FilePath),
		Error:      strPtr(task.Error),
		CreatedAt:  task.CreatedAt,
		UpdatedAt:  task.UpdatedAt,
	}
}

// shortcut: GraphQL Int is 32-bit and the app can't parse larger values, so the biggest videos report 2,147,483,647 views.
// Add an Int64 scalar to show exact counts.
func clampToInt32(value int64) int {
	if value > math.MaxInt32 {
		return math.MaxInt32
	}
	return int(value)
}

func convertSearchResults(results []youtubeService.SearchResult) []*model.SearchResult {
	items := make([]*model.SearchResult, 0, len(results))
	for _, result := range results {
		items = append(items, &model.SearchResult{
			ID:             result.ID,
			Title:          result.Title,
			URL:            result.WebpageURL,
			WebpageURL:     result.WebpageURL,
			Duration:       intPtr(result.Duration),
			DurationString: strPtr(result.DurationString),
			ViewCount:      intPtr(clampToInt32(result.ViewCount)),
			Channel:        strPtr(result.Channel),
			ChannelID:      strPtr(result.ChannelID),
			UploaderID:     strPtr(result.UploaderID),
			Thumbnail:      strPtr(result.Thumbnail),
		})
	}
	return items
}

// maxPlaylistTitleLength matches the size of the playlists.title column.
const maxPlaylistTitleLength = 100

// cleanPlaylistTitle trims a playlist title and rejects blank or oversized ones.
// The app used to save blank titles, which showed up as nameless playlists.
func cleanPlaylistTitle(title string) (string, error) {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return "", errors.New("playlist title can't be empty")
	}
	if utf8.RuneCountInString(trimmed) > maxPlaylistTitleLength {
		return "", fmt.Errorf("playlist title can be at most %d characters", maxPlaylistTitleLength)
	}
	return trimmed, nil
}

// withOffsetTrack makes sure the tapped song is in the queue. The list on screen can be older than the
// server's (an artist's top 10 re-ranked, a playlist edited elsewhere); then the song plays first and
// the rest of the list follows, instead of the tap failing.
func withOffsetTrack(trackIDs []string, offsetTrackID string) []string {
	if offsetTrackID == "" {
		return trackIDs
	}
	for _, id := range trackIDs {
		if id == offsetTrackID {
			return trackIDs
		}
	}
	return append([]string{offsetTrackID}, trackIDs...)
}

func toGraphQLPlaybackInfo(r *streaming.PlaybackInfoResult) *model.PlaybackInfo {
	info := &model.PlaybackInfo{HlsURL: r.HlsURL, DurationMs: r.DurationMs, AlbumID: r.AlbumID}
	if r.YoutubeID != "" {
		info.YoutubeID = &r.YoutubeID
	}
	if r.Mp3Fallback != "" {
		info.Mp3Fallback = &r.Mp3Fallback
	}
	return info
}

// setFollowing follows or unfollows an artist for the signed-in user.
func (r *mutationResolver) setFollowing(ctx context.Context, artistID string, follow bool) (bool, error) {
	userID, err := session.NewGraphQLSessionHelper().RequireSessionForResolver(ctx)
	if err != nil {
		return false, fmt.Errorf("unauthorized: %v", err)
	}
	if err := r.Resolver.ArtistService.SetFollowing(ctx, userID, artistID, follow); err != nil {
		return false, err
	}
	return true, nil
}
