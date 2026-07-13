package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
)

func TestSQLiteStorePersistsLocalSiteAndRedactsTokenAcrossInstances(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "pool.db")
	store, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
	}
	site, err := domain.NewLocalSite(domain.LocalSiteInput{Name: "Local", BaseURL: "http://localhost:3000", AdminToken: "secret"})
	if err != nil {
		t.Fatalf("NewLocalSite returned error: %v", err)
	}
	saved, err := store.SaveLocalSite(context.Background(), site)
	if err != nil {
		t.Fatalf("SaveLocalSite returned error: %v", err)
	}
	if saved.ID != "local" {
		t.Fatalf("local site id = %q, want local", saved.ID)
	}

	reopened, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("reopen SQLite store: %v", err)
	}
	got, ok, err := reopened.GetLocalSite(context.Background())
	if err != nil {
		t.Fatalf("GetLocalSite returned error: %v", err)
	}
	if !ok {
		t.Fatal("local site not found after reopen")
	}
	if got.AdminToken != "secret" || got.BaseURL != "http://localhost:3000" {
		t.Fatalf("unexpected local site after reopen: %+v", got)
	}
}

func TestSQLiteStoreSavesSchedulerSettings(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "pool.db")
	store, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
	}

	settings := SchedulerSettings{
		LocalCollectionIntervalSeconds: 30,
		UpstreamScanIntervalSeconds:    180,
		IdleProbeAfterSeconds:          2400,
		ProbeCooldownSeconds:           900,
		ProbeConcurrency:               2,
		PassiveWindowSeconds:           600,
	}
	if err := store.SaveSchedulerSettings(context.Background(), settings); err != nil {
		t.Fatalf("SaveSchedulerSettings returned error: %v", err)
	}

	reopened, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("reopen SQLite store: %v", err)
	}
	got, err := reopened.GetSchedulerSettings(context.Background())
	if err != nil {
		t.Fatalf("GetSchedulerSettings returned error: %v", err)
	}
	if got.LocalCollectionIntervalSeconds != 30 || got.UpstreamScanIntervalSeconds != 180 || got.PassiveWindowSeconds != 600 {
		t.Fatalf("unexpected scheduler settings: %+v", got)
	}
}

func TestSQLiteStoreAccountControlStateRoundTrip(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "pool.db")
	store, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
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

	reopened, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("reopen SQLite store: %v", err)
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

func TestSQLiteStoreAccountControlStateDefaults(t *testing.T) {
	t.Parallel()

	store, err := NewSQLiteStore(filepath.Join(t.TempDir(), "pool.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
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

func TestSQLiteStoreProbeRunRoundTripAndLatest(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "pool.db")
	store, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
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

	reopened, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("reopen SQLite store: %v", err)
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

func TestSQLiteStoreSavesCollectionSnapshots(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "pool.db")
	store, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
	}
	generatedAt := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)

	if err := store.SaveOverviewSnapshot(context.Background(), OverviewSnapshotRecord{
		SiteID:       "local",
		GeneratedAt:  generatedAt,
		AccountCount: 3,
		ErrorRate:    0.1,
	}); err != nil {
		t.Fatalf("SaveOverviewSnapshot returned error: %v", err)
	}
	if err := store.SaveAccountHealthSnapshot(context.Background(), AccountHealthSnapshotRecord{
		SiteID:      "local",
		GeneratedAt: generatedAt,
		Accounts: []AccountHealthSnapshot{{
			AccountID:   10,
			Name:        "api-key-01",
			Platform:    "openai",
			AuthType:    "api_key",
			Score:       90,
			HealthState: "healthy",
		}},
	}); err != nil {
		t.Fatalf("SaveAccountHealthSnapshot returned error: %v", err)
	}
	if err := store.SaveGroupHealthSnapshot(context.Background(), GroupHealthSnapshotRecord{
		SiteID:      "local",
		GeneratedAt: generatedAt,
		Groups: []GroupHealthSnapshot{{
			GroupID:        1,
			GroupName:      "OpenAI Fast",
			AuthTypeCounts: map[string]int{"api_key": 1},
		}},
	}); err != nil {
		t.Fatalf("SaveGroupHealthSnapshot returned error: %v", err)
	}

	reopened, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("reopen SQLite store: %v", err)
	}
	overview, ok, err := reopened.GetLatestOverviewSnapshot(context.Background(), "local")
	if err != nil || !ok || overview.AccountCount != 3 {
		t.Fatalf("overview = %+v ok=%v err=%v", overview, ok, err)
	}
	accounts, ok, err := reopened.GetLatestAccountHealthSnapshot(context.Background(), "local")
	if err != nil || !ok || len(accounts.Accounts) != 1 {
		t.Fatalf("accounts = %+v ok=%v err=%v", accounts, ok, err)
	}
	groups, ok, err := reopened.GetLatestGroupHealthSnapshot(context.Background(), "local")
	if err != nil || !ok || len(groups.Groups) != 1 {
		t.Fatalf("groups = %+v ok=%v err=%v", groups, ok, err)
	}
}

func TestSQLiteStoreUpstreamSiteCRUDAndSnapshots(t *testing.T) {
	t.Parallel()

	store, err := NewSQLiteStore(filepath.Join(t.TempDir(), "pool.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
	}
	site, err := domain.NewUpstreamSite(domain.UpstreamSiteInput{
		Name:        "Vendor",
		BaseURL:     "https://vendor.example.com",
		Username:    "user@example.com",
		Password:    "password",
		ManualRatio: 7.2,
	})
	if err != nil {
		t.Fatalf("NewUpstreamSite returned error: %v", err)
	}
	saved, err := store.CreateUpstreamSite(context.Background(), site)
	if err != nil {
		t.Fatalf("CreateUpstreamSite returned error: %v", err)
	}
	if saved.ID == "" {
		t.Fatal("upstream site id is empty")
	}
	saved.Password = "new-password"
	saved.SyncIntervalSeconds = 120
	updated, err := store.UpdateUpstreamSite(context.Background(), saved)
	if err != nil {
		t.Fatalf("UpdateUpstreamSite returned error: %v", err)
	}
	if updated.Password != "new-password" || updated.SyncIntervalSeconds != 120 {
		t.Fatalf("unexpected updated upstream site: %+v", updated)
	}

	group := domain.UpstreamGroup{
		UpstreamSiteID:         saved.ID,
		RemoteGroupID:          "42",
		Name:                   "OpenAI Fast",
		Platform:               "openai",
		RateMultiplier:         0.18,
		RechargeRatioCNYPerUSD: 7.2,
		UnitCostCNYPerUSD:      1.296,
		Status:                 "active",
	}
	if err := store.SaveUpstreamGroups(context.Background(), saved.ID, []domain.UpstreamGroup{group}); err != nil {
		t.Fatalf("SaveUpstreamGroups returned error: %v", err)
	}
	groups, err := store.ListUpstreamGroups(context.Background(), saved.ID)
	if err != nil {
		t.Fatalf("ListUpstreamGroups returned error: %v", err)
	}
	if len(groups) != 1 || groups[0].UnitCostCNYPerUSD != 1.296 {
		t.Fatalf("unexpected groups: %+v", groups)
	}

	key := domain.UpstreamAPIKey{
		UpstreamSiteID: saved.ID,
		RemoteKeyID:    "key-1",
		Name:           "Primary",
		KeyPrefix:      "sk-",
		KeySuffix:      "tail",
		RemoteGroupID:  "42",
		GroupName:      "OpenAI Fast",
		Platform:       "openai",
		Status:         "active",
	}
	if err := store.SaveUpstreamAPIKeys(context.Background(), saved.ID, []domain.UpstreamAPIKey{key}); err != nil {
		t.Fatalf("SaveUpstreamAPIKeys returned error: %v", err)
	}
	keys, err := store.ListUpstreamAPIKeys(context.Background(), saved.ID)
	if err != nil {
		t.Fatalf("ListUpstreamAPIKeys returned error: %v", err)
	}
	if len(keys) != 1 || keys[0].RemoteGroupID != "42" {
		t.Fatalf("unexpected keys: %+v", keys)
	}
}
