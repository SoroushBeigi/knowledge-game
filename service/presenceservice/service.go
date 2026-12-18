package presenceservice

import (
	"context"
	"fmt"
	"time"

	"github.com/SoroushBeigi/knowledge-game/dto"
	"github.com/SoroushBeigi/knowledge-game/pkg/richerror"
)

type Config struct {
	Prefix string        `koanf:"prefix"`
	Expire time.Duration `koanf:"expire"`
}

type Repository interface {
	Upsert(ctx context.Context, key string, timestamp int64, expireDuration time.Duration) error
	GetBatch(ctx context.Context, keys []string) (map[string]int64, error)
}

type Service struct {
	config Config
	repo   Repository
}

func New(config Config, repo Repository) *Service {
	return &Service{config: config, repo: repo}
}

func (s Service) UpsertPresence(ctx context.Context, req dto.UpsertPresenceRequest) (dto.UpsertPresenceResponse, error) {
	const op = "presenceservice.UpsertPresence"
	err := s.repo.Upsert(ctx,
		s.presenceKey(req.UserID),
		req.Timestamp,
		s.config.Expire,
	)

	if err != nil {
		return dto.UpsertPresenceResponse{}, richerror.New(op).WithErr(err)
	}

	return dto.UpsertPresenceResponse{}, nil
}

func (s Service) GetPresence(ctx context.Context, req dto.GetPresenceRequest) (dto.GetPresenceResponse, error) {
	const op = "presenceservice.GetPresence"
	if len(req.UserIDs) == 0 {
		return dto.GetPresenceResponse{Items: []dto.GetPresenceItem{}}, nil
	}

	uniqueUserIDs := make([]uint, 0, len(req.UserIDs))
	keys := make([]string, 0, len(req.UserIDs))
	seen := make(map[uint]struct{}, len(req.UserIDs))
	for _, userID := range req.UserIDs {
		if _, ok := seen[userID]; ok {
			continue
		}
		seen[userID] = struct{}{}
		uniqueUserIDs = append(uniqueUserIDs, userID)
		keys = append(keys, s.presenceKey(userID))
	}

	timestamps, err := s.repo.GetBatch(ctx, keys)
	if err != nil {
		return dto.GetPresenceResponse{}, richerror.New(op).WithErr(err)
	}

	items := make([]dto.GetPresenceItem, 0, len(timestamps))
	for i, key := range keys {
		ts, ok := timestamps[key]
		if !ok {
			continue
		}
		items = append(items, dto.GetPresenceItem{
			UserID:    uniqueUserIDs[i],
			Timestamp: ts,
		})
	}

	return dto.GetPresenceResponse{Items: items}, nil
}

func (s Service) presenceKey(userID uint) string {
	return fmt.Sprintf("%s:%d", s.config.Prefix, userID)
}
