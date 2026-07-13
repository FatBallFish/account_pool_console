package policy

import (
	"testing"

	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

func TestResolveMonitoringPolicyAppliesScopePrecedence(t *testing.T) {
	t.Parallel()

	policies := []storage.MonitoringPolicyRecord{
		{
			ID:     "global",
			SiteID: "site_1",
			Name:   "global",
			Scope:  ScopeGlobal,
			Mode:   "cost_first",
			Probe: storage.ProbePolicy{
				Enabled:   true,
				Strategy:  "passive_first",
				Adapter:   "openai",
				Models:    []string{"gpt-4.1-mini"},
				TimeoutMS: 10000,
			},
			FailureAction: storage.FailureActionPolicy{
				Type:            "priority_down",
				PriorityDelta:   10,
				DurationSeconds: 60,
			},
			RecoveryConditions: storage.RecoveryConditionsPolicy{
				SuccessThreshold: 2,
			},
		},
		{
			ID:       "platform",
			SiteID:   "site_1",
			Name:     "openai platform",
			Scope:    ScopePlatform,
			Platform: "openai",
			Probe: storage.ProbePolicy{
				TimeoutMS: 8000,
			},
		},
		{
			ID:      "group",
			SiteID:  "site_1",
			Name:    "group",
			Scope:   ScopeGroup,
			GroupID: 20,
			FailureAction: storage.FailureActionPolicy{
				Type:            "temp_unschedulable",
				PriorityDelta:   30,
				DurationSeconds: 300,
			},
		},
		{
			ID:        "account",
			SiteID:    "site_1",
			Name:      "account",
			Scope:     ScopeAccount,
			AccountID: 100,
			RecoveryConditions: storage.RecoveryConditionsPolicy{
				SuccessThreshold: 5,
			},
		},
	}

	resolved, matched := ResolveMonitoringPolicy(policies, Context{
		SiteID:    "site_1",
		Platform:  "openai",
		GroupIDs:  []int64{20},
		AccountID: 100,
	})

	if len(matched) != 4 {
		t.Fatalf("matched policies length = %d, want 4: %+v", len(matched), matched)
	}
	if resolved.Mode != "cost_first" {
		t.Fatalf("mode = %q, want inherited global mode", resolved.Mode)
	}
	if resolved.Probe.Models[0] != "gpt-4.1-mini" || resolved.Probe.TimeoutMS != 8000 {
		t.Fatalf("probe = %+v, want global models and platform timeout", resolved.Probe)
	}
	if resolved.FailureAction.Type != "temp_unschedulable" || resolved.FailureAction.DurationSeconds != 300 {
		t.Fatalf("failure action = %+v, want group override", resolved.FailureAction)
	}
	if resolved.RecoveryConditions.SuccessThreshold != 5 {
		t.Fatalf("recovery success threshold = %d, want account override", resolved.RecoveryConditions.SuccessThreshold)
	}
}

func TestResolveMonitoringPolicyPreservesExplicitEmptyModelOverride(t *testing.T) {
	t.Parallel()

	policies := []storage.MonitoringPolicyRecord{
		{
			ID:     "global",
			SiteID: "site_1",
			Name:   "global",
			Scope:  ScopeGlobal,
			Probe: storage.ProbePolicy{
				Models: []string{"gpt-4.1-mini"},
			},
		},
		{
			ID:       "platform",
			SiteID:   "site_1",
			Name:     "platform",
			Scope:    ScopePlatform,
			Platform: "openai",
			Probe: storage.ProbePolicy{
				Models: []string{},
			},
			ExplicitEmptyFields: storage.MonitoringPolicyExplicitEmpty{
				ProbeModels: true,
			},
		},
	}

	resolved, _ := ResolveMonitoringPolicy(policies, Context{
		SiteID:   "site_1",
		Platform: "openai",
	})

	if resolved.Probe.Models == nil || len(resolved.Probe.Models) != 0 {
		t.Fatalf("probe models = %#v, want explicit empty override", resolved.Probe.Models)
	}
}
