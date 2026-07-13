package inventory

import (
	"context"
	"testing"

	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
)

func TestServiceSyncBuildsDomainInventory(t *testing.T) {
	t.Parallel()

	source := fakeSource{
		snapshot: domain.AssetSnapshot{
			Accounts: []domain.AccountAsset{{
				RemoteID:    10,
				Name:        "openai-01",
				Platform:    "openai",
				Status:      "active",
				Schedulable: true,
				Priority:    20,
			}},
			Groups: []domain.GroupAsset{{
				RemoteID:       1,
				Name:           "OpenAI Fast",
				Platform:       "openai",
				RateMultiplier: 0.18,
				Status:         "active",
			}},
		},
	}

	service := NewService(&source)
	result, err := service.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync returned error: %v", err)
	}

	if result.Inventory.Platforms["openai"].SchedulableCount != 1 {
		t.Fatalf("openai schedulable count = %d, want 1", result.Inventory.Platforms["openai"].SchedulableCount)
	}
	if !source.called {
		t.Fatal("source was not called")
	}
}

type fakeSource struct {
	called   bool
	snapshot domain.AssetSnapshot
}

func (f *fakeSource) FetchAssetSnapshot(context.Context) (domain.AssetSnapshot, error) {
	f.called = true
	return f.snapshot, nil
}
