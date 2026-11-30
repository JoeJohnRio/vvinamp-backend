package song

import (
	"context"
	"errors"
	"reflect"
	"testing"
	dbModel "vvinamp/model"
	"vvinamp/model/dto"

	"github.com/google/uuid"
	"go.uber.org/zap"
)

type stubSongRepo struct {
	randomTracks []*dto.TrackWithDetails
	randomErr    error
	randomCalls  int
	lastLimit    int
	lastExclude  []string
}

func (r *stubSongRepo) GetTracksWithDetails(context.Context, []string) ([]*dto.TrackWithDetails, error) {
	return nil, nil
}
func (r *stubSongRepo) GetTrackByID(context.Context, string) (*dbModel.Track, error) {
	return nil, nil
}
func (r *stubSongRepo) GetTrackByYoutubeID(context.Context, string) (*dbModel.Track, error) {
	return nil, nil
}
func (r *stubSongRepo) GetAlbumByID(context.Context, string) (*dbModel.Album, error) {
	return nil, nil
}
func (r *stubSongRepo) GetTracksByAlbumID(context.Context, string) ([]*dbModel.Track, error) {
	return nil, nil
}
func (r *stubSongRepo) GetTracksByAlbumIDWithDetails(context.Context, string) ([]*dto.TrackWithDetails, error) {
	return nil, nil
}
func (r *stubSongRepo) GetTracksByArtists(context.Context, []string, int, []string) ([]*dto.TrackWithDetails, error) {
	return nil, nil
}
func (r *stubSongRepo) GetRandomTracks(_ context.Context, limit int, excludeIds []string) ([]*dto.TrackWithDetails, error) {
	r.randomCalls++
	r.lastLimit = limit
	r.lastExclude = excludeIds
	if r.randomErr != nil {
		return nil, r.randomErr
	}
	return r.randomTracks, nil
}

func TestTrackIDsOnly(t *testing.T) {
	songID := "3f1c2b9e-8a4d-4c1e-9b7a-2d5e6f708192"
	got := trackIDsOnly([]string{songID, "dQw4w9WgXcQ", ""})
	if want := []string{songID}; !reflect.DeepEqual(got, want) {
		t.Fatalf("trackIDsOnly = %v, want %v", got, want)
	}
}

func TestGetRecommendedTracksFallsBackToRandomWhenSignedOut(t *testing.T) {
	id := uuid.MustParse("3f1c2b9e-8a4d-4c1e-9b7a-2d5e6f708192")
	repo := &stubSongRepo{
		randomTracks: []*dto.TrackWithDetails{{ID: id, Title: "Fallback"}},
	}
	svc := &songService{Repository: repo, logger: zap.NewNop()}

	got, err := svc.GetRecommendedTracks(context.Background(), 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 || got[0].ID != id {
		t.Fatalf("got = %v, want track %s", got, id)
	}
	if repo.randomCalls != 1 || repo.lastLimit != 5 || len(repo.lastExclude) != 0 {
		t.Fatalf("unexpected random call: calls=%d limit=%d exclude=%v", repo.randomCalls, repo.lastLimit, repo.lastExclude)
	}
}

func TestGetRecommendedTracksPropagatesRandomErrorWithoutDuplicateCall(t *testing.T) {
	wantErr := errors.New("db down")
	repo := &stubSongRepo{randomErr: wantErr}
	svc := &songService{Repository: repo, logger: zap.NewNop()}

	if _, err := svc.GetRecommendedTracks(context.Background(), 5); !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want %v", err, wantErr)
	}
	if repo.randomCalls != 1 {
		t.Fatalf("randomCalls = %d, want 1", repo.randomCalls)
	}
}
