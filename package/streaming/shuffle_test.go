package streaming

import (
	"context"
	"reflect"
	"sort"
	"testing"

	"vvinamp/graphql/model"
)

func tracks(ids ...string) []*model.TrackMinimal {
	out := make([]*model.TrackMinimal, len(ids))
	for i, id := range ids {
		out[i] = &model.TrackMinimal{TrackID: id}
	}
	return out
}

func ids(ts []*model.TrackMinimal) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.TrackID
	}
	return out
}

func sorted(s []string) []string {
	c := append([]string{}, s...)
	sort.Strings(c)
	return c
}

var context10 = []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10"}

func TestStartQueueInOrderWhenShuffleIsOff(t *testing.T) {
	svc, ctx := &Service{}, context.Background()

	q, err := svc.StartQueue(ctx, "u", tracks(context10...), 3)
	if err != nil {
		t.Fatal(err)
	}
	if q.CurrentTrack.TrackID != "4" || !reflect.DeepEqual(ids(q.PreviousTrack), []string{"1", "2", "3"}) ||
		!reflect.DeepEqual(ids(q.UpcomingTrack), []string{"5", "6", "7", "8", "9", "10"}) {
		t.Fatalf("unexpected queue: current %s, previous %v, upcoming %v", q.CurrentTrack.TrackID, ids(q.PreviousTrack), ids(q.UpcomingTrack))
	}
}

func TestStartQueueWithShuffleOnKeepsTheTappedSongFirst(t *testing.T) {
	svc, ctx := &Service{}, context.Background()
	if _, err := svc.SetShuffle(ctx, "u", true); err != nil {
		t.Fatal(err)
	}

	q, err := svc.StartQueue(ctx, "u", tracks(context10...), 3)
	if err != nil {
		t.Fatal(err)
	}
	if !q.IsShuffle || q.CurrentTrack.TrackID != "4" || len(q.PreviousTrack) != 0 {
		t.Fatalf("want shuffle on, 4 playing, no history; got %+v", q)
	}
	want := []string{"1", "10", "2", "3", "5", "6", "7", "8", "9"}
	if !reflect.DeepEqual(sorted(ids(q.UpcomingTrack)), want) {
		t.Fatalf("upcoming should be every other song, got %v", ids(q.UpcomingTrack))
	}
}

func TestShuffleOnKeepsCurrentAndHistory(t *testing.T) {
	svc, ctx := &Service{}, context.Background()
	if _, err := svc.StartQueue(ctx, "u", tracks(context10...), 3); err != nil {
		t.Fatal(err)
	}

	q, err := svc.SetShuffle(ctx, "u", true)
	if err != nil {
		t.Fatal(err)
	}
	if !q.IsShuffle || q.CurrentTrack.TrackID != "4" || !reflect.DeepEqual(ids(q.PreviousTrack), []string{"1", "2", "3"}) {
		t.Fatalf("current and history must not change, got %+v", q)
	}
	if !reflect.DeepEqual(sorted(ids(q.UpcomingTrack)), sorted([]string{"5", "6", "7", "8", "9", "10"})) {
		t.Fatalf("shuffle must keep the same songs to come, got %v", ids(q.UpcomingTrack))
	}
}

func TestShuffleOffCarriesOnAfterTheCurrentSongAndWrapsAround(t *testing.T) {
	svc, ctx := &Service{}, context.Background()
	if _, err := svc.SetShuffle(ctx, "u", true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartQueue(ctx, "u", tracks(context10...), 6); err != nil { // "7" is playing
		t.Fatal(err)
	}
	// A song added with Add to Queue isn't part of the context. (AddToQueue itself needs the song
	// repository, so the song is put in directly.)
	q, _ := svc.GetPlayerQueue(ctx, "u")
	q.UpcomingTrack = append(q.UpcomingTrack, &model.TrackMinimal{TrackID: "added"})
	if err := svc.SetPlayerQueue(ctx, "u", q); err != nil {
		t.Fatal(err)
	}

	q, err := svc.SetShuffle(ctx, "u", false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"added", "8", "9", "10", "1", "2", "3", "4", "5", "6"}
	if q.IsShuffle || !reflect.DeepEqual(ids(q.UpcomingTrack), want) {
		t.Fatalf("got shuffle %v, upcoming %v; want off, %v", q.IsShuffle, ids(q.UpcomingTrack), want)
	}
}

func TestShuffleStaysOnWhenTheQueueIsCleared(t *testing.T) {
	svc, ctx := &Service{}, context.Background()
	if _, err := svc.SetShuffle(ctx, "u", true); err != nil {
		t.Fatal(err)
	}
	q, err := svc.ClearQueue(ctx, "u")
	if err != nil {
		t.Fatal(err)
	}
	if !q.IsShuffle {
		t.Fatal("clearing the songs must keep the shuffle mode")
	}
}

func TestStartAnywhereIsTheFirstSongUnlessShuffleIsOn(t *testing.T) {
	svc, ctx := &Service{}, context.Background()
	q, err := svc.StartQueue(ctx, "u", tracks(context10...), StartAnywhere)
	if err != nil {
		t.Fatal(err)
	}
	if q.CurrentTrack.TrackID != "1" {
		t.Fatalf("without shuffle, Play starts at the first song; got %s", q.CurrentTrack.TrackID)
	}

	if _, err := svc.SetShuffle(ctx, "u", true); err != nil {
		t.Fatal(err)
	}
	starts := map[string]bool{}
	for i := 0; i < 50; i++ {
		q, err := svc.StartQueue(ctx, "u", tracks(context10...), StartAnywhere)
		if err != nil {
			t.Fatal(err)
		}
		starts[q.CurrentTrack.TrackID] = true
		if len(q.UpcomingTrack) != 9 {
			t.Fatalf("every other song should come after the first, got %d", len(q.UpcomingTrack))
		}
	}
	if len(starts) < 2 {
		t.Fatalf("with shuffle on, Play should start at different songs; always got %v", starts)
	}
}
