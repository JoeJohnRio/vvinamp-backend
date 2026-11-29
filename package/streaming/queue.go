package streaming

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"sort"
	"vvinamp/graphql/model"
	"vvinamp/model/dto"

	"github.com/google/uuid"

	"github.com/redis/go-redis/v9"
)

func getQueueKey(userId string) string {
	return fmt.Sprintf("player_queue:%s", userId)
}
func (s *Service) GetPlayerQueue(ctx context.Context, userId string) (*model.PlayerQueue, error) {
	key := getQueueKey(userId)
	val, err := s.loadQueue(ctx, key)

	// If no queue exists in Redis, return a fresh one
	if err == redis.Nil {
		return &model.PlayerQueue{
			UpcomingTrack: []*model.TrackMinimal{},
			PreviousTrack: []*model.TrackMinimal{}, // Initialize this too
		}, nil
	} else if err != nil {
		return nil, fmt.Errorf("failed to get queue from redis: %w", err)
	}

	var queue model.PlayerQueue
	if err := json.Unmarshal([]byte(val), &queue); err != nil {
		return nil, fmt.Errorf("failed to unmarshal queue: %w", err)
	}

	// Ensure slices are initialized if they unmarshalled as nil
	if queue.UpcomingTrack == nil {
		queue.UpcomingTrack = []*model.TrackMinimal{}
	}
	if queue.PreviousTrack == nil {
		queue.PreviousTrack = []*model.TrackMinimal{}
	}

	return &queue, nil
}

func (s *Service) savePlayerQueue(ctx context.Context, userId string, queue *model.PlayerQueue) error {
	key := getQueueKey(userId)
	data, err := json.Marshal(queue)
	if err != nil {
		return fmt.Errorf("failed to marshal queue: %w", err)
	}

	return s.storeQueue(ctx, key, string(data))
}

func (s *Service) loadQueue(ctx context.Context, key string) (string, error) {
	if s.Redis != nil {
		return s.Redis.Get(ctx, key).Result()
	}

	val, ok := s.memoryQueues.Load(key)
	if !ok {
		return "", redis.Nil
	}
	return val.(string), nil
}

func (s *Service) storeQueue(ctx context.Context, key, data string) error {
	if s.Redis != nil {
		return s.Redis.Set(ctx, key, data, 0).Err()
	}

	// shortcut: without Redis the queue lives in this instance's memory and is lost on restart. Set REDIS_URL to persist it.
	s.memoryQueues.Store(key, data)
	return nil
}

func (s *Service) SetPlayerQueue(ctx context.Context, userId string, queue *model.PlayerQueue) error {
	return s.savePlayerQueue(ctx, userId, queue)
}

func (s *Service) AddToQueue(ctx context.Context, userId string, trackIds []string) (*model.PlayerQueue, error) {
	queue, err := s.GetPlayerQueue(ctx, userId)
	if err != nil {
		return nil, err
	}

	tracksWithDetails, err := s.Repo.GetTracksWithDetails(ctx, trackIds)
	if err != nil {
		return nil, err
	}

	for _, t := range tracksWithDetails {
		queue.UpcomingTrack = append(queue.UpcomingTrack, toTrackMinimal(t))
	}
	// 3. Save to Redis
	if err := s.savePlayerQueue(ctx, userId, queue); err != nil {
		return nil, err
	}

	return queue, nil
}

func (s *Service) ClearQueue(ctx context.Context, userId string) (*model.PlayerQueue, error) {
	old, err := s.GetPlayerQueue(ctx, userId)
	if err != nil {
		return nil, err
	}
	// Shuffle is the user's mode, so it outlives the songs.
	queue := &model.PlayerQueue{
		UpcomingTrack: []*model.TrackMinimal{},
		IsShuffle:     old.IsShuffle,
	}

	if err := s.savePlayerQueue(ctx, userId, queue); err != nil {
		return nil, err
	}

	return queue, nil
}

func (s *Service) SkipToPrevious(ctx context.Context, userId string) (*model.PlayerQueue, error) {
	queue, err := s.GetPlayerQueue(ctx, userId)
	if err != nil {
		return nil, err
	}

	if len(queue.PreviousTrack) > 0 {
		// 1. If there's a current track, push it back to the front of upcoming
		if queue.CurrentTrack != nil {
			queue.UpcomingTrack = append(
				[]*model.TrackMinimal{queue.CurrentTrack},
				queue.UpcomingTrack...,
			)
		}

		// 2. Pop the last item from previous to be the new current
		lastIndex := len(queue.PreviousTrack) - 1
		prevTrack := queue.PreviousTrack[lastIndex]
		queue.CurrentTrack = prevTrack
		queue.PreviousTrack = queue.PreviousTrack[:lastIndex]
	}

	if err := s.savePlayerQueue(ctx, userId, queue); err != nil {
		return nil, err
	}
	return queue, nil
}

func (s *Service) SkipToNext(ctx context.Context, userId string) (*model.PlayerQueue, error) {
	queue, err := s.GetPlayerQueue(ctx, userId)
	if err != nil {
		return nil, err
	}

	// The queue ran out: keep going with songs not played in it yet, like autoplay after an album.
	if len(queue.UpcomingTrack) == 0 {
		queue.UpcomingTrack = s.autoplayTracks(ctx, queue)
	}
	// Nothing left at all: leave the queue as it was, so the current song stays playable.
	if len(queue.UpcomingTrack) == 0 {
		return nil, fmt.Errorf("no more songs to play")
	}

	// 1. Add current track to the end of the previous track history
	if queue.CurrentTrack != nil {
		queue.PreviousTrack = append(queue.PreviousTrack, queue.CurrentTrack)
	}

	// 2. Shift the first upcoming track to be the new current track
	queue.CurrentTrack = queue.UpcomingTrack[0]
	queue.UpcomingTrack = queue.UpcomingTrack[1:]

	// Save to Redis
	if err := s.savePlayerQueue(ctx, userId, queue); err != nil {
		return nil, err
	}

	return queue, nil
}

// IDOrNil leaves an ID out when the database row had none.
func IDOrNil(id uuid.UUID) *string {
	if id == uuid.Nil {
		return nil
	}
	s := id.String()
	return &s
}

// autoplayTracks picks random songs that aren't anywhere in the queue yet.
// shortcut: random, not based on what was playing; GetRecommendedTracks could replace it later.
func (s *Service) autoplayTracks(ctx context.Context, queue *model.PlayerQueue) []*model.TrackMinimal {
	var exclude []string
	for _, t := range append(append([]*model.TrackMinimal{queue.CurrentTrack}, queue.PreviousTrack...), queue.UpcomingTrack...) {
		if t != nil {
			exclude = append(exclude, t.TrackID)
		}
	}
	tracks, err := s.Repo.GetRandomTracks(ctx, 10, exclude)
	if err != nil {
		return nil
	}
	upcoming := make([]*model.TrackMinimal, 0, len(tracks))
	for _, t := range tracks {
		upcoming = append(upcoming, toTrackMinimal(t))
	}
	return upcoming
}

func toTrackMinimal(t *dto.TrackWithDetails) *model.TrackMinimal {
	title, artistName, coverURL := t.Title, t.ArtistName, t.AlbumCoverURL
	return &model.TrackMinimal{
		TrackID:                t.ID.String(),
		Title:                  &title,
		Artist:                 &artistName,
		ArtistID:               IDOrNil(t.ArtistID),
		AlbumID:                IDOrNil(t.AlbumID),
		CoverImageURL:          &coverURL,
		ArtistBio:              t.ArtistBio,
		ArtistProfileImageURL:  t.ArtistProfileImageUrl,
		ArtistMonthlyListeners: t.ArtistMonthlyListeners,
		YoutubeID:              t.YoutubeID,
	}
}

// The order a context was started in, kept apart from the queue so turning shuffle off can restore it.
func getOrderKey(userId string) string {
	return fmt.Sprintf("player_queue_order:%s", userId)
}

// StartAnywhere as StartQueue's offset starts at the first track, or a random one with shuffle on.
const StartAnywhere = -1

// StartQueue plays tracks starting at tracks[offset]. With shuffle on, every other track of the
// context comes after it in a random order; otherwise the ones before it are history.
func (s *Service) StartQueue(ctx context.Context, userId string, tracks []*model.TrackMinimal, offset int) (*model.PlayerQueue, error) {
	old, err := s.GetPlayerQueue(ctx, userId)
	if err != nil {
		return nil, err
	}
	if offset == StartAnywhere {
		offset = 0
		if old.IsShuffle {
			offset = rand.Intn(len(tracks))
		}
	}
	queue := &model.PlayerQueue{
		CurrentTrack:  tracks[offset],
		PreviousTrack: append([]*model.TrackMinimal{}, tracks[:offset]...),
		UpcomingTrack: append([]*model.TrackMinimal{}, tracks[offset+1:]...),
		IsShuffle:     old.IsShuffle,
	}
	if queue.IsShuffle {
		queue.UpcomingTrack = append(queue.PreviousTrack, queue.UpcomingTrack...)
		queue.PreviousTrack = []*model.TrackMinimal{}
		shuffleTracks(queue.UpcomingTrack)
	}

	order := make([]string, len(tracks))
	for i, t := range tracks {
		order[i] = t.TrackID
	}
	if err := s.saveOrder(ctx, userId, order); err != nil {
		return nil, err
	}
	if err := s.savePlayerQueue(ctx, userId, queue); err != nil {
		return nil, err
	}
	return queue, nil
}

// SetShuffle turns shuffle on or off for the songs still to come. The current song and the history
// stay as they are. Off puts the songs back in the context's order, carrying on after the current song.
func (s *Service) SetShuffle(ctx context.Context, userId string, on bool) (*model.PlayerQueue, error) {
	queue, err := s.GetPlayerQueue(ctx, userId)
	if err != nil {
		return nil, err
	}
	if queue.IsShuffle != on {
		queue.IsShuffle = on
		if on {
			shuffleTracks(queue.UpcomingTrack)
		} else {
			order, err := s.loadOrder(ctx, userId)
			if err != nil {
				return nil, err
			}
			unshuffle(queue, order)
		}
		if err := s.savePlayerQueue(ctx, userId, queue); err != nil {
			return nil, err
		}
	}
	return queue, nil
}

func shuffleTracks(tracks []*model.TrackMinimal) {
	rand.Shuffle(len(tracks), func(i, j int) { tracks[i], tracks[j] = tracks[j], tracks[i] })
}

// unshuffle sorts the songs still to come by their place in the context, counting from the current
// song so playback carries on after it and wraps around. Songs added with Add to Queue aren't in the
// context, so they stay first.
func unshuffle(queue *model.PlayerQueue, order []string) {
	n := len(order)
	position := make(map[string]int, n)
	for i, id := range order {
		position[id] = i
	}
	start := 0
	if queue.CurrentTrack != nil {
		if p, ok := position[queue.CurrentTrack.TrackID]; ok {
			start = p
		}
	}
	rank := func(t *model.TrackMinimal) int {
		p, ok := position[t.TrackID]
		if !ok {
			return -1
		}
		return (p - start + n) % n
	}
	sort.SliceStable(queue.UpcomingTrack, func(i, j int) bool {
		return rank(queue.UpcomingTrack[i]) < rank(queue.UpcomingTrack[j])
	})
}

func (s *Service) saveOrder(ctx context.Context, userId string, order []string) error {
	data, err := json.Marshal(order)
	if err != nil {
		return err
	}
	return s.storeQueue(ctx, getOrderKey(userId), string(data))
}

func (s *Service) loadOrder(ctx context.Context, userId string) ([]string, error) {
	val, err := s.loadQueue(ctx, getOrderKey(userId))
	if err == redis.Nil {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var order []string
	return order, json.Unmarshal([]byte(val), &order)
}
