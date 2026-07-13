package domain

import "testing"

func TestBuildInventoryGroupsAccountsByPlatform(t *testing.T) {
	t.Parallel()

	snapshot := AssetSnapshot{
		Accounts: []AccountAsset{
			{
				RemoteID:        10,
				Name:            "openai-01",
				Platform:        "openai",
				Status:          "active",
				Schedulable:     true,
				Priority:        20,
				GroupIDs:        []int64{1},
				AvailableModels: []string{"gpt-4.1-mini"},
			},
			{
				RemoteID:    11,
				Name:        "claude-01",
				Platform:    "anthropic",
				Status:      "error",
				Schedulable: false,
				Priority:    80,
				GroupIDs:    []int64{2},
			},
		},
		Groups: []GroupAsset{
			{RemoteID: 1, Name: "OpenAI Fast", Platform: "openai", RateMultiplier: 0.18, Status: "active"},
			{RemoteID: 2, Name: "Claude Stable", Platform: "anthropic", RateMultiplier: 0.35, Status: "active"},
		},
	}

	inventory := BuildInventory(snapshot)

	if len(inventory.Accounts) != 2 {
		t.Fatalf("accounts length = %d, want 2", len(inventory.Accounts))
	}
	if inventory.Accounts[0].StabilityScore != 70 {
		t.Fatalf("default stability score = %v, want 70", inventory.Accounts[0].StabilityScore)
	}
	if len(inventory.AccountGroupHealth) != 2 {
		t.Fatalf("account group health length = %d, want 2", len(inventory.AccountGroupHealth))
	}
	openAIGroupHealth := inventory.AccountGroupHealth[0]
	if openAIGroupHealth.AccountID != 10 || openAIGroupHealth.GroupID != 1 || openAIGroupHealth.GroupName != "OpenAI Fast" {
		t.Fatalf("unexpected openai account group health: %+v", openAIGroupHealth)
	}
	if openAIGroupHealth.Score != DefaultStabilityScore || openAIGroupHealth.CostCNYPerUSD != 0.18 {
		t.Fatalf("unexpected openai account group score/cost: %+v", openAIGroupHealth)
	}

	openAI := inventory.Platforms["openai"]
	if openAI.Platform != "openai" || openAI.AccountCount != 1 || openAI.SchedulableCount != 1 {
		t.Fatalf("unexpected openai platform summary: %+v", openAI)
	}
	if openAI.AverageStabilityScore != 70 {
		t.Fatalf("openai average score = %v, want 70", openAI.AverageStabilityScore)
	}

	anthropic := inventory.Platforms["anthropic"]
	if anthropic.Platform != "anthropic" || anthropic.AccountCount != 1 || anthropic.SchedulableCount != 0 || anthropic.AbnormalCount != 1 {
		t.Fatalf("unexpected anthropic platform summary: %+v", anthropic)
	}
}

func TestBuildInventoryCreatesAccountGroupHealthForMultiGroupAccount(t *testing.T) {
	t.Parallel()

	inventory := BuildInventory(AssetSnapshot{
		Accounts: []AccountAsset{{
			RemoteID:    10,
			Name:        "openai-01",
			Platform:    "openai",
			Status:      "active",
			Schedulable: true,
			GroupIDs:    []int64{1, 2},
		}},
		Groups: []GroupAsset{
			{RemoteID: 1, Name: "Fast", Platform: "openai", RateMultiplier: 0.18, Status: "active"},
			{RemoteID: 2, Name: "Stable", Platform: "openai", RateMultiplier: 0.3, Status: "active"},
		},
	})

	if len(inventory.AccountGroupHealth) != 2 {
		t.Fatalf("account group health length = %d, want 2", len(inventory.AccountGroupHealth))
	}
	if inventory.AccountGroupHealth[0].GroupID != 1 || inventory.AccountGroupHealth[1].GroupID != 2 {
		t.Fatalf("unexpected account group health ordering: %+v", inventory.AccountGroupHealth)
	}
}
