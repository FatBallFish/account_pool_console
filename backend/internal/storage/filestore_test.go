package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/probe"
)

func TestFileStoreSavesSitesAndLatestInventory(t *testing.T) {
	t.Parallel()

	store, err := NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}

	site, err := domain.NewSite(domain.CreateSiteInput{
		Name:       "Local",
		BaseURL:    "http://localhost:3000",
		AdminToken: "token",
		Role:       domain.SiteRoleLocal,
	})
	if err != nil {
		t.Fatalf("NewSite returned error: %v", err)
	}

	saved, err := store.CreateSite(context.Background(), site)
	if err != nil {
		t.Fatalf("CreateSite returned error: %v", err)
	}
	if saved.ID == "" {
		t.Fatal("saved site ID is empty")
	}

	sites, err := store.ListSites(context.Background())
	if err != nil {
		t.Fatalf("ListSites returned error: %v", err)
	}
	if len(sites) != 1 || sites[0].BaseURL != "http://localhost:3000" {
		t.Fatalf("unexpected sites: %+v", sites)
	}

	inventory := domain.Inventory{
		Accounts: []domain.AccountMirror{{RemoteID: 10, Name: "openai-01", Platform: "openai"}},
		Groups:   []domain.GroupMirror{{RemoteID: 1, Name: "OpenAI Fast", Platform: "openai"}},
		Platforms: map[string]domain.PlatformSummary{
			"openai": {Platform: "openai", AccountCount: 1, SchedulableCount: 1},
		},
	}
	if err := store.SaveInventory(context.Background(), saved.ID, inventory); err != nil {
		t.Fatalf("SaveInventory returned error: %v", err)
	}

	latest, ok, err := store.GetLatestInventory(context.Background(), saved.ID)
	if err != nil {
		t.Fatalf("GetLatestInventory returned error: %v", err)
	}
	if !ok {
		t.Fatal("latest inventory not found")
	}
	if latest.Inventory.Platforms["openai"].AccountCount != 1 {
		t.Fatalf("unexpected latest inventory: %+v", latest)
	}
}

func TestFileStorePersistsAcrossInstances(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "state.json")
	store, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	site, err := domain.NewSite(domain.CreateSiteInput{Name: "Local", BaseURL: "http://localhost:3000"})
	if err != nil {
		t.Fatalf("NewSite returned error: %v", err)
	}
	if _, err := store.CreateSite(context.Background(), site); err != nil {
		t.Fatalf("CreateSite returned error: %v", err)
	}

	reopened, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("reopen NewFileStore returned error: %v", err)
	}
	sites, err := reopened.ListSites(context.Background())
	if err != nil {
		t.Fatalf("ListSites returned error: %v", err)
	}
	if len(sites) != 1 || sites[0].Name != "Local" {
		t.Fatalf("unexpected reopened sites: %+v", sites)
	}
}

func TestFileStoreSavesSchedulerSettings(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "state.json")
	store, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}

	defaults, err := store.GetSchedulerSettings(context.Background())
	if err != nil {
		t.Fatalf("GetSchedulerSettings returned error: %v", err)
	}
	if defaults.LocalCollectionIntervalSeconds != 60 || defaults.UpstreamScanIntervalSeconds != 60 {
		t.Fatalf("unexpected default scheduler settings: %+v", defaults)
	}

	settings := SchedulerSettings{
		LocalCollectionIntervalSeconds: 45,
		UpstreamScanIntervalSeconds:    120,
		IdleProbeAfterSeconds:          1800,
		ProbeCooldownSeconds:           600,
		ProbeConcurrency:               4,
		PassiveWindowSeconds:           300,
	}
	if err := store.SaveSchedulerSettings(context.Background(), settings); err != nil {
		t.Fatalf("SaveSchedulerSettings returned error: %v", err)
	}

	reopened, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("reopen NewFileStore returned error: %v", err)
	}
	got, err := reopened.GetSchedulerSettings(context.Background())
	if err != nil {
		t.Fatalf("GetSchedulerSettings after reopen returned error: %v", err)
	}
	if got.LocalCollectionIntervalSeconds != 45 || got.UpstreamScanIntervalSeconds != 120 || got.ProbeConcurrency != 4 {
		t.Fatalf("unexpected scheduler settings after reopen: %+v", got)
	}
}

func TestFileStoreSavesCollectionSnapshots(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "state.json")
	store, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	generatedAt := time.Date(2026, 7, 3, 9, 0, 0, 0, time.UTC)

	overview := OverviewSnapshotRecord{
		SiteID:       "local",
		GeneratedAt:  generatedAt,
		AccountCount: 2,
		ErrorRate:    0.25,
	}
	if err := store.SaveOverviewSnapshot(context.Background(), overview); err != nil {
		t.Fatalf("SaveOverviewSnapshot returned error: %v", err)
	}
	accounts := AccountHealthSnapshotRecord{
		SiteID:      "local",
		GeneratedAt: generatedAt,
		Accounts: []AccountHealthSnapshot{{
			AccountID:   10,
			Name:        "api-key-01",
			Email:       "user@example.com",
			Platform:    "openai",
			AuthType:    "api_key",
			Score:       88,
			HealthState: "healthy",
			Groups:      []AccountGroupRef{{GroupID: 1, GroupName: "OpenAI Fast"}},
			Connectivity: []ConnectivityBucket{{
				BucketStart:  generatedAt,
				Status:       "ok",
				SuccessCount: 3,
			}},
		}},
	}
	if err := store.SaveAccountHealthSnapshot(context.Background(), accounts); err != nil {
		t.Fatalf("SaveAccountHealthSnapshot returned error: %v", err)
	}
	groups := GroupHealthSnapshotRecord{
		SiteID:      "local",
		GeneratedAt: generatedAt,
		Groups: []GroupHealthSnapshot{{
			GroupID:        1,
			GroupName:      "OpenAI Fast",
			Platform:       "openai",
			Score:          88,
			AuthTypeCounts: map[string]int{"api_key": 1},
		}},
	}
	if err := store.SaveGroupHealthSnapshot(context.Background(), groups); err != nil {
		t.Fatalf("SaveGroupHealthSnapshot returned error: %v", err)
	}

	reopened, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("reopen NewFileStore returned error: %v", err)
	}
	gotOverview, ok, err := reopened.GetLatestOverviewSnapshot(context.Background(), "local")
	if err != nil || !ok {
		t.Fatalf("GetLatestOverviewSnapshot ok=%v err=%v", ok, err)
	}
	if gotOverview.AccountCount != 2 || gotOverview.ErrorRate != 0.25 {
		t.Fatalf("unexpected overview snapshot: %+v", gotOverview)
	}
	gotAccounts, ok, err := reopened.GetLatestAccountHealthSnapshot(context.Background(), "local")
	if err != nil || !ok {
		t.Fatalf("GetLatestAccountHealthSnapshot ok=%v err=%v", ok, err)
	}
	if len(gotAccounts.Accounts) != 1 || gotAccounts.Accounts[0].Email != "user@example.com" || gotAccounts.Accounts[0].Connectivity[0].SuccessCount != 3 {
		t.Fatalf("unexpected account snapshot: %+v", gotAccounts)
	}
	gotGroups, ok, err := reopened.GetLatestGroupHealthSnapshot(context.Background(), "local")
	if err != nil || !ok {
		t.Fatalf("GetLatestGroupHealthSnapshot ok=%v err=%v", ok, err)
	}
	if len(gotGroups.Groups) != 1 || gotGroups.Groups[0].AuthTypeCounts["api_key"] != 1 {
		t.Fatalf("unexpected group snapshot: %+v", gotGroups)
	}
}

func TestFileStoreDeleteSiteRemovesSiteAndScopedRecords(t *testing.T) {
	t.Parallel()

	store, err := NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	site, err := domain.NewSite(domain.CreateSiteInput{Name: "Local", BaseURL: "http://localhost:3000"})
	if err != nil {
		t.Fatalf("NewSite returned error: %v", err)
	}
	saved, err := store.CreateSite(context.Background(), site)
	if err != nil {
		t.Fatalf("CreateSite returned error: %v", err)
	}
	if err := store.SaveInventory(context.Background(), saved.ID, domain.Inventory{}); err != nil {
		t.Fatalf("SaveInventory returned error: %v", err)
	}
	if _, err := store.SaveBalanceSample(context.Background(), BalanceSampleRecord{SiteID: saved.ID, AvailableCredit: 10}); err != nil {
		t.Fatalf("SaveBalanceSample returned error: %v", err)
	}
	if _, err := store.SaveMonitoringPolicy(context.Background(), MonitoringPolicyRecord{SiteID: saved.ID, Name: "Global", Scope: "global"}); err != nil {
		t.Fatalf("SaveMonitoringPolicy returned error: %v", err)
	}

	deleted, err := store.DeleteSite(context.Background(), saved.ID)
	if err != nil {
		t.Fatalf("DeleteSite returned error: %v", err)
	}
	if !deleted {
		t.Fatal("DeleteSite deleted=false, want true")
	}
	sites, err := store.ListSites(context.Background())
	if err != nil {
		t.Fatalf("ListSites returned error: %v", err)
	}
	if len(sites) != 0 {
		t.Fatalf("sites = %+v, want empty after delete", sites)
	}
	if _, ok, err := store.GetLatestInventory(context.Background(), saved.ID); err != nil || ok {
		t.Fatalf("inventory after delete ok=%v err=%v, want missing", ok, err)
	}
	if _, ok, err := store.GetLatestBalanceSample(context.Background(), saved.ID); err != nil || ok {
		t.Fatalf("balance after delete ok=%v err=%v, want missing", ok, err)
	}
	policies, err := store.ListMonitoringPolicies(context.Background(), saved.ID)
	if err != nil {
		t.Fatalf("ListMonitoringPolicies returned error: %v", err)
	}
	if len(policies) != 0 {
		t.Fatalf("policies = %+v, want empty after delete", policies)
	}
}

func TestFileStoreSavesLatestProbeResult(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "state.json")
	store, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	checkedAt := time.Date(2026, 6, 26, 12, 0, 0, 0, time.UTC)
	record := ProbeRecord{
		SiteID:    "site_1",
		AccountID: 10,
		Model:     "gpt-4.1-mini",
		CheckedAt: checkedAt,
		Result: probe.Result{
			Status:     probe.StatusOperational,
			StatusCode: 200,
			Message:    "pong",
			LatencyMS:  123,
		},
	}

	if err := store.SaveProbeResult(context.Background(), record); err != nil {
		t.Fatalf("SaveProbeResult returned error: %v", err)
	}
	latest, ok, err := store.GetLatestProbeResult(context.Background(), "site_1", 10)
	if err != nil {
		t.Fatalf("GetLatestProbeResult returned error: %v", err)
	}
	if !ok {
		t.Fatal("latest probe result not found")
	}
	if latest.Model != "gpt-4.1-mini" || latest.Result.Status != probe.StatusOperational || !latest.CheckedAt.Equal(checkedAt) {
		t.Fatalf("unexpected latest probe result: %+v", latest)
	}

	reopened, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("reopen NewFileStore returned error: %v", err)
	}
	persisted, ok, err := reopened.GetLatestProbeResult(context.Background(), "site_1", 10)
	if err != nil || !ok || persisted.Result.Message != "pong" {
		t.Fatalf("persisted probe result = %+v ok=%v err=%v", persisted, ok, err)
	}
}

func TestFileStoreSavesDecisionPlanAndEvents(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "state.json")
	store, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	plan := DecisionPlanRecord{
		SiteID: "site_1",
		Mode:   "shadow",
		Actions: []DecisionActionRecord{{
			AccountID:       10,
			AccountName:     "openai-01",
			Platform:        "openai",
			ActionType:      "priority_down",
			Reason:          "degraded",
			CurrentPriority: 20,
			TargetPriority:  80,
		}},
	}
	saved, err := store.SaveDecisionPlan(context.Background(), plan)
	if err != nil {
		t.Fatalf("SaveDecisionPlan returned error: %v", err)
	}
	if saved.ID == "" || saved.CreatedAt.IsZero() {
		t.Fatalf("saved plan missing ID or CreatedAt: %+v", saved)
	}
	latest, ok, err := store.GetDecisionPlan(context.Background(), saved.ID)
	if err != nil || !ok || len(latest.Actions) != 1 {
		t.Fatalf("GetDecisionPlan = %+v ok=%v err=%v", latest, ok, err)
	}

	event := EventRecord{
		SiteID:    "site_1",
		AccountID: 10,
		Level:     "info",
		EventType: "decision_generated",
		Title:     "Decision generated",
		Message:   "1 action generated",
	}
	if result, err := store.SaveEvent(context.Background(), event); err != nil {
		t.Fatalf("SaveEvent returned error: %v", err)
	} else if !result.Created || result.Event.ID == "" {
		t.Fatalf("SaveEvent result = %+v, want created event", result)
	}
	events, err := store.ListEvents(context.Background(), "site_1", 20)
	if err != nil {
		t.Fatalf("ListEvents returned error: %v", err)
	}
	if len(events) != 1 || events[0].ID == "" || events[0].EventType != "decision_generated" {
		t.Fatalf("unexpected events: %+v", events)
	}
}

func TestFileStoreSuppressesDuplicateAlertEvents(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "state.json")
	store, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	firstAt := time.Date(2026, 6, 26, 10, 0, 0, 0, time.UTC)
	secondAt := firstAt.Add(5 * time.Minute)
	baseEvent := EventRecord{
		SiteID:    "site_1",
		AccountID: 10,
		Level:     "warning",
		EventType: "account_failure_detected",
		Title:     "Account failed",
		CreatedAt: firstAt,
	}
	if result, err := store.SaveEvent(context.Background(), baseEvent); err != nil {
		t.Fatalf("SaveEvent first returned error: %v", err)
	} else if !result.Created {
		t.Fatalf("first SaveEvent result = %+v, want created", result)
	}
	baseEvent.Message = "same account failed again"
	baseEvent.CreatedAt = secondAt
	if result, err := store.SaveEvent(context.Background(), baseEvent); err != nil {
		t.Fatalf("SaveEvent duplicate returned error: %v", err)
	} else if result.Created || result.Event.SuppressedCount != 1 {
		t.Fatalf("duplicate SaveEvent result = %+v, want suppressed existing event", result)
	}
	events, err := store.ListEvents(context.Background(), "site_1", 20)
	if err != nil {
		t.Fatalf("ListEvents returned error: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("events length = %d, want duplicate suppressed into one event: %+v", len(events), events)
	}
	if events[0].SuppressedCount != 1 || !events[0].LastSeenAt.Equal(secondAt) {
		t.Fatalf("suppression metadata = count %d last %v, want count 1 and second timestamp", events[0].SuppressedCount, events[0].LastSeenAt)
	}
}

func TestFileStoreDoesNotSuppressRecoveryEvents(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "state.json")
	store, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	now := time.Date(2026, 6, 26, 10, 0, 0, 0, time.UTC)
	for i := 0; i < 2; i++ {
		if result, err := store.SaveEvent(context.Background(), EventRecord{
			SiteID:    "site_1",
			AccountID: 10,
			Level:     "info",
			EventType: "account_recovered",
			Title:     "Account recovered",
			CreatedAt: now.Add(time.Duration(i) * time.Minute),
		}); err != nil {
			t.Fatalf("SaveEvent recovery %d returned error: %v", i, err)
		} else if !result.Created {
			t.Fatalf("SaveEvent recovery %d result = %+v, want always created", i, result)
		}
	}
	events, err := store.ListEvents(context.Background(), "site_1", 20)
	if err != nil {
		t.Fatalf("ListEvents returned error: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("recovery events length = %d, want no suppression: %+v", len(events), events)
	}
}

func TestFileStoreSavesAlertChannels(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "state.json")
	store, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	channel, err := store.SaveAlertChannel(context.Background(), AlertChannelRecord{
		SiteID:      "site_1",
		Name:        "Ops Webhook",
		Type:        "webhook",
		EndpointURL: "https://ops.example.com/webhook",
		Status:      "active",
	})
	if err != nil {
		t.Fatalf("SaveAlertChannel returned error: %v", err)
	}
	if channel.ID == "" || channel.CreatedAt.IsZero() || channel.UpdatedAt.IsZero() {
		t.Fatalf("saved channel missing generated fields: %+v", channel)
	}
	channels, err := store.ListAlertChannels(context.Background(), "site_1")
	if err != nil {
		t.Fatalf("ListAlertChannels returned error: %v", err)
	}
	if len(channels) != 1 || channels[0].ID != channel.ID || channels[0].EndpointURL != "https://ops.example.com/webhook" {
		t.Fatalf("channels = %+v, want saved webhook", channels)
	}
}

func TestFileStoreSavesAlertDeliveriesNewestFirst(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "state.json")
	store, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	first, err := store.SaveAlertDelivery(context.Background(), AlertDeliveryRecord{
		SiteID:      "site_1",
		EventID:     "event_1",
		ChannelID:   "channel_1",
		ChannelType: "webhook",
		Success:     true,
		StatusCode:  202,
	})
	if err != nil {
		t.Fatalf("SaveAlertDelivery first returned error: %v", err)
	}
	second, err := store.SaveAlertDelivery(context.Background(), AlertDeliveryRecord{
		SiteID:      "site_1",
		EventID:     "event_2",
		ChannelID:   "channel_1",
		ChannelType: "webhook",
		Success:     false,
		Error:       "timeout",
	})
	if err != nil {
		t.Fatalf("SaveAlertDelivery second returned error: %v", err)
	}
	if first.ID == "" || second.ID == "" || first.ID == second.ID {
		t.Fatalf("delivery IDs = %q %q, want generated unique IDs", first.ID, second.ID)
	}
	deliveries, err := store.ListAlertDeliveries(context.Background(), "site_1", 20)
	if err != nil {
		t.Fatalf("ListAlertDeliveries returned error: %v", err)
	}
	if len(deliveries) != 2 || deliveries[0].ID != second.ID || deliveries[1].ID != first.ID {
		t.Fatalf("deliveries = %+v, want newest first", deliveries)
	}
}

func TestFileStoreSavesActuatorRunsByIDAndIdempotencyKey(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "state.json")
	store, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	saved, err := store.SaveActuatorRun(context.Background(), ActuatorRunRecord{
		SiteID:         "site_1",
		PlanID:         "plan_1",
		Mode:           "canary",
		Status:         "applied",
		IdempotencyKey: "apply-1",
		Results: []ActuatorActionResult{{
			AccountID: 10,
			Before:    ActuatorAccountSnapshot{Priority: 20},
			After:     ActuatorAccountSnapshot{Priority: 80},
			Applied:   true,
		}},
	})
	if err != nil {
		t.Fatalf("SaveActuatorRun returned error: %v", err)
	}
	if saved.ID == "" {
		t.Fatalf("saved run missing ID: %+v", saved)
	}

	byID, ok, err := store.GetActuatorRun(context.Background(), saved.ID)
	if err != nil || !ok || len(byID.Results) != 1 {
		t.Fatalf("GetActuatorRun = %+v ok=%v err=%v", byID, ok, err)
	}
	byKey, ok, err := store.GetActuatorRunByKey(context.Background(), "site_1", "apply-1")
	if err != nil || !ok || byKey.ID != saved.ID {
		t.Fatalf("GetActuatorRunByKey = %+v ok=%v err=%v", byKey, ok, err)
	}
}

func TestFileStoreListsActuatorRunsNewestFirst(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "state.json")
	store, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	first, err := store.SaveActuatorRun(context.Background(), ActuatorRunRecord{
		SiteID:    "site_1",
		PlanID:    "plan_1",
		Mode:      "dry_run",
		Status:    "previewed",
		CreatedAt: time.Date(2026, 6, 26, 10, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("SaveActuatorRun first returned error: %v", err)
	}
	second, err := store.SaveActuatorRun(context.Background(), ActuatorRunRecord{
		SiteID:    "site_1",
		PlanID:    "plan_2",
		Mode:      "canary",
		Status:    "applied",
		CreatedAt: time.Date(2026, 6, 26, 11, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("SaveActuatorRun second returned error: %v", err)
	}
	_, err = store.SaveActuatorRun(context.Background(), ActuatorRunRecord{
		SiteID: "site_2",
		PlanID: "plan_other",
		Mode:   "dry_run",
		Status: "previewed",
	})
	if err != nil {
		t.Fatalf("SaveActuatorRun other site returned error: %v", err)
	}

	runs, err := store.ListActuatorRuns(context.Background(), "site_1", 10)
	if err != nil {
		t.Fatalf("ListActuatorRuns returned error: %v", err)
	}
	if len(runs) != 2 || runs[0].ID != second.ID || runs[1].ID != first.ID {
		t.Fatalf("runs = %+v, want newest first site-scoped runs", runs)
	}
	limited, err := store.ListActuatorRuns(context.Background(), "site_1", 1)
	if err != nil {
		t.Fatalf("ListActuatorRuns limited returned error: %v", err)
	}
	if len(limited) != 1 || limited[0].ID != second.ID {
		t.Fatalf("limited runs = %+v, want newest one", limited)
	}
}

func TestFileStoreSavesAndMarksDueRestoreSchedules(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "state.json")
	store, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	now := time.Date(2026, 6, 26, 12, 0, 0, 0, time.UTC)
	schedule, err := store.SaveRestoreSchedule(context.Background(), RestoreScheduleRecord{
		SiteID:          "site_1",
		RunID:           "run_1",
		AccountID:       10,
		RestorePriority: 20,
		RestoreAt:       now.Add(-time.Minute),
		Status:          RestoreStatusPending,
	})
	if err != nil {
		t.Fatalf("SaveRestoreSchedule returned error: %v", err)
	}
	if schedule.ID == "" || schedule.CreatedAt.IsZero() {
		t.Fatalf("schedule missing ID or CreatedAt: %+v", schedule)
	}
	if _, err := store.SaveRestoreSchedule(context.Background(), RestoreScheduleRecord{
		SiteID:          "site_1",
		RunID:           "run_2",
		AccountID:       11,
		RestorePriority: 30,
		RestoreAt:       now.Add(time.Hour),
		Status:          RestoreStatusPending,
	}); err != nil {
		t.Fatalf("SaveRestoreSchedule future returned error: %v", err)
	}

	due, err := store.ListDueRestoreSchedules(context.Background(), "site_1", now, 10)
	if err != nil {
		t.Fatalf("ListDueRestoreSchedules returned error: %v", err)
	}
	if len(due) != 1 || due[0].AccountID != 10 {
		t.Fatalf("due schedules = %+v, want only account 10", due)
	}
	if err := store.MarkRestoreScheduleStatus(context.Background(), due[0].ID, RestoreStatusRestored, "restored"); err != nil {
		t.Fatalf("MarkRestoreScheduleStatus returned error: %v", err)
	}
	due, err = store.ListDueRestoreSchedules(context.Background(), "site_1", now, 10)
	if err != nil {
		t.Fatalf("ListDueRestoreSchedules after mark returned error: %v", err)
	}
	if len(due) != 0 {
		t.Fatalf("due after mark = %+v, want none", due)
	}
}

func TestFileStoreSavesUpstreamKeysCostSnapshotsAndBalanceSamples(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "state.json")
	store, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	key, err := store.SaveUpstreamKey(context.Background(), UpstreamKeyRecord{
		SiteID:                  "site_1",
		Name:                    "OpenAI cheap key",
		Platform:                "openai",
		GroupID:                 100,
		GroupName:               "OpenAI Fast",
		GroupRateMultiplier:     0.18,
		RechargeRatioCNYPerUSDT: 7.2,
		KeyPrefix:               "sk-test",
		Source:                  "manual",
		Status:                  "active",
	})
	if err != nil {
		t.Fatalf("SaveUpstreamKey returned error: %v", err)
	}
	if key.ID == "" || key.CostCNYPerUSD != 1.296 {
		t.Fatalf("saved key = %+v, want ID and calculated cost 1.296", key)
	}
	keys, err := store.ListUpstreamKeys(context.Background(), "site_1")
	if err != nil {
		t.Fatalf("ListUpstreamKeys returned error: %v", err)
	}
	if len(keys) != 1 || keys[0].ID != key.ID {
		t.Fatalf("keys = %+v, want saved key", keys)
	}
	byID, ok, err := store.GetUpstreamKey(context.Background(), key.ID)
	if err != nil || !ok || byID.ID != key.ID {
		t.Fatalf("GetUpstreamKey = %+v ok=%v err=%v", byID, ok, err)
	}
	if _, err := store.SaveCostSnapshot(context.Background(), CostSnapshotRecord{
		SiteID:        "site_1",
		UpstreamKeyID: key.ID,
		CostCNYPerUSD: key.CostCNYPerUSD,
		Reason:        "created",
	}); err != nil {
		t.Fatalf("SaveCostSnapshot returned error: %v", err)
	}
	snapshots, err := store.ListCostSnapshots(context.Background(), key.ID)
	if err != nil {
		t.Fatalf("ListCostSnapshots returned error: %v", err)
	}
	if len(snapshots) != 1 || snapshots[0].CostCNYPerUSD != key.CostCNYPerUSD {
		t.Fatalf("snapshots = %+v, want cost snapshot", snapshots)
	}

	sample, err := store.SaveBalanceSample(context.Background(), BalanceSampleRecord{
		SiteID:          "site_1",
		AvailableCredit: 100,
		Source:          "manual",
		BurnRate1H:      10,
		BurnRate6H:      6,
		BurnRate24H:     2,
	})
	if err != nil {
		t.Fatalf("SaveBalanceSample returned error: %v", err)
	}
	if sample.ETAHours <= 13 || sample.Level != "warning" {
		t.Fatalf("balance sample = %+v, want warning eta", sample)
	}
	latest, ok, err := store.GetLatestBalanceSample(context.Background(), "site_1")
	if err != nil || !ok || latest.ID != sample.ID {
		t.Fatalf("GetLatestBalanceSample = %+v ok=%v err=%v", latest, ok, err)
	}
}

func TestFileStoreLinksUpstreamKeyToAccountsIdempotently(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "state.json")
	store, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	first, err := store.SaveUpstreamKeyAccountLink(context.Background(), UpstreamKeyAccountLinkRecord{
		SiteID:        "site_1",
		UpstreamKeyID: "ukey_1",
		AccountID:     10,
		AccountName:   "openai-01",
		Status:        "linked",
	})
	if err != nil {
		t.Fatalf("SaveUpstreamKeyAccountLink returned error: %v", err)
	}
	duplicate, err := store.SaveUpstreamKeyAccountLink(context.Background(), UpstreamKeyAccountLinkRecord{
		SiteID:        "site_1",
		UpstreamKeyID: "ukey_1",
		AccountID:     10,
		AccountName:   "openai-01",
		Status:        "linked",
	})
	if err != nil {
		t.Fatalf("duplicate SaveUpstreamKeyAccountLink returned error: %v", err)
	}
	if duplicate.ID != first.ID {
		t.Fatalf("duplicate link ID = %q, want original %q", duplicate.ID, first.ID)
	}
	if _, err := store.SaveUpstreamKeyAccountLink(context.Background(), UpstreamKeyAccountLinkRecord{
		SiteID:        "site_1",
		UpstreamKeyID: "ukey_1",
		AccountID:     11,
		AccountName:   "openai-02",
		Status:        "linked",
	}); err != nil {
		t.Fatalf("second account SaveUpstreamKeyAccountLink returned error: %v", err)
	}
	links, err := store.ListUpstreamKeyAccountLinks(context.Background(), "site_1", "ukey_1")
	if err != nil {
		t.Fatalf("ListUpstreamKeyAccountLinks returned error: %v", err)
	}
	if len(links) != 2 {
		t.Fatalf("links length = %d, want 2: %+v", len(links), links)
	}
}

func TestFileStoreSavesMonitoringPolicies(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "state.json")
	store, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	policy, err := store.SaveMonitoringPolicy(context.Background(), MonitoringPolicyRecord{
		SiteID:   "site_1",
		Name:     "OpenAI default",
		Scope:    "platform",
		Platform: "openai",
	})
	if err != nil {
		t.Fatalf("SaveMonitoringPolicy returned error: %v", err)
	}
	if policy.ID == "" || policy.PassiveDetection.WindowSeconds != 300 || policy.Probe.Strategy != "passive_first" {
		t.Fatalf("policy defaults not applied: %+v", policy)
	}

	reopened, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("reopen NewFileStore returned error: %v", err)
	}
	policies, err := reopened.ListMonitoringPolicies(context.Background(), "site_1")
	if err != nil {
		t.Fatalf("ListMonitoringPolicies returned error: %v", err)
	}
	if len(policies) != 1 || policies[0].ID != policy.ID || policies[0].Platform != "openai" {
		t.Fatalf("policies = %+v, want persisted policy", policies)
	}
}

func TestFileStoreAccountControlStateRoundTrip(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "state.json")
	store, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	now := time.Date(2026, 7, 4, 10, 0, 0, 0, time.UTC)

	saved, err := store.SaveAccountControlState(context.Background(), AccountControlStateRecord{
		SiteID:               "local",
		AccountID:            101,
		MonitorEnabled:       true,
		Managed:              true,
		ControlState:         "managed_healthy",
		ConsecutiveSuccesses: 2,
		CreatedAt:            now,
	})
	if err != nil {
		t.Fatalf("SaveAccountControlState returned error: %v", err)
	}
	if saved.ID == "" {
		t.Fatal("saved account control state ID is empty")
	}
	if saved.UpdatedAt.IsZero() {
		t.Fatal("saved account control state UpdatedAt is zero")
	}

	reopened, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("reopen NewFileStore returned error: %v", err)
	}
	got, ok, err := reopened.GetAccountControlState(context.Background(), "local", 101)
	if err != nil || !ok {
		t.Fatalf("GetAccountControlState ok=%v err=%v", ok, err)
	}
	if got.ID != saved.ID || got.ControlState != "managed_healthy" || !got.Managed || got.ConsecutiveSuccesses != 2 {
		t.Fatalf("unexpected account control state: %+v", got)
	}
	listed, err := reopened.ListAccountControlStates(context.Background(), "local")
	if err != nil {
		t.Fatalf("ListAccountControlStates returned error: %v", err)
	}
	if len(listed) != 1 || listed[0].AccountID != 101 {
		t.Fatalf("unexpected account control state list: %+v", listed)
	}
}

func TestFileStoreAccountControlStateDefaults(t *testing.T) {
	t.Parallel()

	store, err := NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}

	unmanaged, err := store.SaveAccountControlState(context.Background(), AccountControlStateRecord{
		SiteID:    "local",
		AccountID: 201,
	})
	if err != nil {
		t.Fatalf("SaveAccountControlState unmanaged returned error: %v", err)
	}
	if unmanaged.ControlState != "unmanaged" {
		t.Fatalf("unmanaged default state = %q, want unmanaged", unmanaged.ControlState)
	}

	observing, err := store.SaveAccountControlState(context.Background(), AccountControlStateRecord{
		SiteID:         "local",
		AccountID:      202,
		MonitorEnabled: true,
	})
	if err != nil {
		t.Fatalf("SaveAccountControlState observing returned error: %v", err)
	}
	if observing.ControlState != "observing" {
		t.Fatalf("observing default state = %q, want observing", observing.ControlState)
	}

	managed, err := store.SaveAccountControlState(context.Background(), AccountControlStateRecord{
		SiteID:         "local",
		AccountID:      203,
		MonitorEnabled: true,
		Managed:        true,
	})
	if err != nil {
		t.Fatalf("SaveAccountControlState managed returned error: %v", err)
	}
	if managed.ControlState != "managed_healthy" {
		t.Fatalf("managed default state = %q, want managed_healthy", managed.ControlState)
	}
}

func TestFileStoreProbeRunRoundTripAndLatest(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "state.json")
	store, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	firstTime := time.Date(2026, 7, 4, 10, 0, 0, 0, time.UTC)
	secondTime := firstTime.Add(time.Minute)

	first, err := store.SaveProbeRun(context.Background(), ProbeRunRecord{
		SiteID:               "local",
		AccountID:            101,
		PolicyID:             "policy_1",
		Status:               "failed",
		SuccessCount:         0,
		FailureCount:         1,
		RequiredSuccessCount: 1,
		LatencyThresholdMS:   1000,
		StartedAt:            firstTime,
		FinishedAt:           firstTime.Add(time.Second),
		Results: []ProbeRunResultRecord{{
			Model:     "gpt-a",
			Status:    "failed",
			LatencyMS: 50,
		}},
	})
	if err != nil {
		t.Fatalf("SaveProbeRun first returned error: %v", err)
	}
	second, err := store.SaveProbeRun(context.Background(), ProbeRunRecord{
		SiteID:               "local",
		AccountID:            101,
		PolicyID:             "policy_1",
		Status:               "passed",
		SuccessCount:         1,
		FailureCount:         0,
		RequiredSuccessCount: 1,
		LatencyThresholdMS:   1000,
		StartedAt:            secondTime,
		FinishedAt:           secondTime.Add(time.Second),
		Results: []ProbeRunResultRecord{{
			Model:     "gpt-a",
			Status:    "success",
			LatencyMS: 80,
		}},
	})
	if err != nil {
		t.Fatalf("SaveProbeRun second returned error: %v", err)
	}
	if first.ID == "" || second.ID == "" || first.ID == second.ID {
		t.Fatalf("unexpected probe run IDs: first=%q second=%q", first.ID, second.ID)
	}

	reopened, err := NewFileStore(path)
	if err != nil {
		t.Fatalf("reopen NewFileStore returned error: %v", err)
	}
	latest, ok, err := reopened.GetLatestProbeRun(context.Background(), "local", 101)
	if err != nil || !ok {
		t.Fatalf("GetLatestProbeRun ok=%v err=%v", ok, err)
	}
	if latest.ID != second.ID || latest.Status != "passed" || len(latest.Results) != 1 {
		t.Fatalf("unexpected latest probe run: %+v", latest)
	}
	runs, err := reopened.ListProbeRuns(context.Background(), "local", 101, 10)
	if err != nil {
		t.Fatalf("ListProbeRuns returned error: %v", err)
	}
	if len(runs) != 2 || runs[0].ID != second.ID || runs[1].ID != first.ID {
		t.Fatalf("unexpected probe runs: %+v", runs)
	}
}
