package service

import (
	"context"
	"errors"
	"testing"

	dbModel "vvinamp/model"
	"vvinamp/model/dto"
)

// fakeRepo keeps follows in memory; only the follow-related methods do anything.
type fakeRepo struct {
	artists map[string]bool
	follows map[[2]string]bool
}

func newFakeRepo(artistIDs ...string) *fakeRepo {
	r := &fakeRepo{artists: map[string]bool{}, follows: map[[2]string]bool{}}
	for _, id := range artistIDs {
		r.artists[id] = true
	}
	return r
}

func (r *fakeRepo) GetArtistByID(_ context.Context, id string, _ *string) (*dbModel.Artist, error) {
	if !r.artists[id] {
		return nil, errors.New("artist not found")
	}
	return &dbModel.Artist{ID: id}, nil
}

func (r *fakeRepo) IsUserFollowingArtist(_ context.Context, userID, artistID string) (bool, error) {
	return r.follows[[2]string{userID, artistID}], nil
}

func (r *fakeRepo) FollowArtist(_ context.Context, userID, artistID string) error {
	r.follows[[2]string{userID, artistID}] = true
	return nil
}

func (r *fakeRepo) UnfollowArtist(_ context.Context, userID, artistID string) error {
	delete(r.follows, [2]string{userID, artistID})
	return nil
}

func (r *fakeRepo) GetFollowedArtists(_ context.Context, userID string) ([]*dbModel.Artist, error) {
	var out []*dbModel.Artist
	for k := range r.follows {
		if k[0] == userID {
			out = append(out, &dbModel.Artist{ID: k[1]})
		}
	}
	return out, nil
}

func (r *fakeRepo) GetTopSongsByArtist(context.Context, string, *string) ([]*dto.TrackWithDetails, error) {
	return nil, nil
}

func (r *fakeRepo) GetTopReleasesByArtist(context.Context, string, *string) ([]*dbModel.Album, error) {
	return nil, nil
}

func TestFollowingTwiceAndUnfollowing(t *testing.T) {
	ctx, user := context.Background(), "u1"
	svc := NewService(newFakeRepo("a1"))

	for i := 0; i < 2; i++ {
		if err := svc.SetFollowing(ctx, user, "a1", true); err != nil {
			t.Fatalf("follow %d: %v", i+1, err)
		}
	}
	if !svc.IsFollowing(ctx, &user, "a1") {
		t.Fatal("expected to follow a1")
	}
	if got, _ := svc.GetFollowedArtists(ctx, user); len(got) != 1 {
		t.Fatalf("followed artists = %d, want 1", len(got))
	}

	for i := 0; i < 2; i++ {
		if err := svc.SetFollowing(ctx, user, "a1", false); err != nil {
			t.Fatalf("unfollow %d: %v", i+1, err)
		}
	}
	if svc.IsFollowing(ctx, &user, "a1") {
		t.Fatal("expected to no longer follow a1")
	}
}

func TestFollowingAnUnknownArtistFails(t *testing.T) {
	svc := NewService(newFakeRepo("a1"))
	if err := svc.SetFollowing(context.Background(), "u1", "missing", true); err == nil {
		t.Fatal("expected an error for an unknown artist")
	}
}

func TestSignedOutUserFollowsNobody(t *testing.T) {
	repo := newFakeRepo("a1")
	_ = repo.FollowArtist(context.Background(), "u1", "a1")
	if NewService(repo).IsFollowing(context.Background(), nil, "a1") {
		t.Fatal("a signed-out user can't be following")
	}
}
