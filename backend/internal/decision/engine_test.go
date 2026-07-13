package decision

import (
	"testing"

	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/health"
)

func TestEngineGeneratesShadowActionsFromHealthStates(t *testing.T) {
	t.Parallel()

	accounts := []domain.AccountMirror{
		{RemoteID: 1, Name: "healthy", Platform: "openai", Status: "active", Schedulable: true, Priority: 50},
		{RemoteID: 2, Name: "degraded", Platform: "openai", Status: "active", Schedulable: true, Priority: 20},
		{RemoteID: 3, Name: "ejected", Platform: "openai", Status: "active", Schedulable: true, Priority: 10},
	}
	healthResults := map[int64]health.Result{
		1: {AccountID: 1, Score: 96, HealthState: "healthy", Source: health.SourcePassiveTraffic},
		2: {AccountID: 2, Score: 62, HealthState: "degraded", Source: health.SourcePassiveTraffic},
		3: {AccountID: 3, Score: 20, HealthState: "ejected", Source: health.SourcePassiveTraffic},
	}

	plan := NewEngine(DefaultPolicy()).BuildShadowPlan("site_1", accounts, healthResults)
	if plan.Mode != ModeShadow {
		t.Fatalf("mode = %q, want shadow", plan.Mode)
	}
	if len(plan.Actions) != 3 {
		t.Fatalf("actions length = %d, want 3: %+v", len(plan.Actions), plan.Actions)
	}
	assertAction(t, findAction(t, plan.Actions, 1), 1, ActionPriorityRebalance, 10)
	assertAction(t, findAction(t, plan.Actions, 2), 2, ActionPriorityDown, 80)
	ejected := findAction(t, plan.Actions, 3)
	assertAction(t, ejected, 3, ActionTempUnschedulable, 90)
	if ejected.TTLSeconds == 0 {
		t.Fatalf("temp unschedulable TTL = 0, want default ttl")
	}
}

func TestEngineRebalancesHealthyAccountsByStrategy(t *testing.T) {
	t.Parallel()

	accounts := []domain.AccountMirror{
		{RemoteID: 1, Name: "cheap-stable", Platform: "openai", Status: "active", Schedulable: true, Priority: 40},
		{RemoteID: 2, Name: "expensive-very-stable", Platform: "openai", Status: "active", Schedulable: true, Priority: 40},
	}
	healthResults := map[int64]health.Result{
		1: {AccountID: 1, Score: 91, HealthState: "healthy", Source: health.SourcePassiveTraffic},
		2: {AccountID: 2, Score: 99, HealthState: "healthy", Source: health.SourcePassiveTraffic},
	}
	costs := map[int64]float64{
		1: 1.2,
		2: 3.8,
	}

	costFirst := NewEngine(Policy{
		Mode:                         ModeCostFirst,
		HealthyPriorityBuckets:       []int{10, 60},
		MinPriorityDeltaForRebalance: 1,
	}).BuildShadowPlanWithCosts("site_1", accounts, healthResults, costs)
	assertAction(t, findAction(t, costFirst.Actions, 1), 1, ActionPriorityRebalance, 10)
	assertAction(t, findAction(t, costFirst.Actions, 2), 2, ActionPriorityRebalance, 60)

	stabilityFirst := NewEngine(Policy{
		Mode:                         ModeStabilityFirst,
		HealthyPriorityBuckets:       []int{10, 60},
		MinPriorityDeltaForRebalance: 1,
	}).BuildShadowPlanWithCosts("site_1", accounts, healthResults, costs)
	assertAction(t, findAction(t, stabilityFirst.Actions, 2), 2, ActionPriorityRebalance, 10)
	assertAction(t, findAction(t, stabilityFirst.Actions, 1), 1, ActionPriorityRebalance, 60)
}

func assertAction(t *testing.T, action Action, accountID int64, actionType string, targetPriority int) {
	t.Helper()
	if action.AccountID != accountID || action.ActionType != actionType || action.TargetPriority != targetPriority {
		t.Fatalf("action = %+v, want account=%d type=%s priority=%d", action, accountID, actionType, targetPriority)
	}
}

func findAction(t *testing.T, actions []Action, accountID int64) Action {
	t.Helper()
	for _, action := range actions {
		if action.AccountID == accountID {
			return action
		}
	}
	t.Fatalf("action for account %d not found in %+v", accountID, actions)
	return Action{}
}
