package inventory

import (
	"context"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
)

type Source interface {
	FetchAssetSnapshot(ctx context.Context) (domain.AssetSnapshot, error)
}

type Service struct {
	source Source
}

type SyncResult struct {
	SyncedAt  time.Time
	Inventory domain.Inventory
}

func NewService(source Source) *Service {
	return &Service{source: source}
}

func (s *Service) Sync(ctx context.Context) (*SyncResult, error) {
	snapshot, err := s.source.FetchAssetSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	return &SyncResult{
		SyncedAt:  time.Now(),
		Inventory: domain.BuildInventory(snapshot),
	}, nil
}
