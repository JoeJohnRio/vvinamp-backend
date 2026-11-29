package service

import (
	"context"
	dbModel "vvinamp/model"
	"vvinamp/model/dto"
	"vvinamp/package/artist/repository"
)

type key string

const (
	Key key = "artist"
)

type ArtistService interface {
	GetArtistHeaderByID(ctx context.Context, artistID string, userID *string) (*dbModel.Artist, bool, error)
	GetArtistScreenData(ctx context.Context, artistID string, userID *string) (*dbModel.Artist, []*dto.TrackWithDetails, []*dbModel.Album, error)
	GetArtistByID(ctx context.Context, artistID string) (*dbModel.Artist, error)
	IsFollowing(ctx context.Context, userID *string, artistID string) bool
	SetFollowing(ctx context.Context, userID, artistID string, follow bool) error
	GetFollowedArtists(ctx context.Context, userID string) ([]*dbModel.Artist, error)
}

type artistService struct {
	repo repository.ArtistRepository
}

func NewService(repo repository.ArtistRepository) ArtistService {
	return &artistService{repo: repo}
}

func (s *artistService) GetArtistByID(ctx context.Context, artistID string) (*dbModel.Artist, error) {
	return s.repo.GetArtistByID(ctx, artistID, nil)
}

func (s *artistService) GetArtistHeaderByID(ctx context.Context, artistID string, userID *string) (*dbModel.Artist, bool, error) {
	artist, err := s.repo.GetArtistByID(ctx, artistID, userID)
	if err != nil {
		return nil, false, err
	}

	isFollowed := false
	if userID != nil {
		isFollowed, err = s.repo.IsUserFollowingArtist(ctx, *userID, artistID)
		if err != nil {
		}
	}

	return artist, isFollowed, nil
}

func (s *artistService) GetArtistScreenData(ctx context.Context, artistID string, userID *string) (*dbModel.Artist, []*dto.TrackWithDetails, []*dbModel.Album, error) {
	artist, err := s.repo.GetArtistByID(ctx, artistID, userID)
	if err != nil {
		return nil, nil, nil, err
	}

	topSongs, err := s.repo.GetTopSongsByArtist(ctx, artistID, userID)
	if err != nil {
		topSongs = []*dto.TrackWithDetails{}
	}

	topReleases, err := s.repo.GetTopReleasesByArtist(ctx, artistID, userID)
	if err != nil {
		topReleases = []*dbModel.Album{}
	}

	return artist, topSongs, topReleases, nil
}

// IsFollowing is false for a signed-out user, or when the check fails.
func (s *artistService) IsFollowing(ctx context.Context, userID *string, artistID string) bool {
	if userID == nil {
		return false
	}
	following, err := s.repo.IsUserFollowingArtist(ctx, *userID, artistID)
	return err == nil && following
}

// SetFollowing follows or unfollows an artist. Doing either twice is fine; an unknown artist is an error.
func (s *artistService) SetFollowing(ctx context.Context, userID, artistID string, follow bool) error {
	if _, err := s.repo.GetArtistByID(ctx, artistID, nil); err != nil {
		return err
	}
	if follow {
		return s.repo.FollowArtist(ctx, userID, artistID)
	}
	return s.repo.UnfollowArtist(ctx, userID, artistID)
}

func (s *artistService) GetFollowedArtists(ctx context.Context, userID string) ([]*dbModel.Artist, error) {
	return s.repo.GetFollowedArtists(ctx, userID)
}
