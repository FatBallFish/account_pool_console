package collector

import (
	"context"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/control"
	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/health"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

func TestLocalCollectorBuildsSnapshotsForGroupedAccounts(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	local, err := domain.NewLocalSite(domain.LocalSiteInput{
		Name:       "Local",
		BaseURL:    "http://sub2api.local",
		AdminToken: "secret",
	})
	if err != nil {
		t.Fatalf("NewLocalSite returned error: %v", err)
	}
	if _, err := store.SaveLocalSite(context.Background(), local); err != nil {
		t.Fatalf("SaveLocalSite returned error: %v", err)
	}
	key, err := store.SaveUpstreamKey(context.Background(), storage.UpstreamKeyRecord{
		SiteID:                  "local",
		Name:                    "OpenAI cost key",
		Platform:                "openai",
		GroupID:                 1,
		GroupName:               "OpenAI Fast",
		GroupRateMultiplier:     0.2,
		RechargeRatioCNYPerUSDT: 7.2,
	})
	if err != nil {
		t.Fatalf("SaveUpstreamKey returned error: %v", err)
	}
	if _, err := store.SaveUpstreamKeyAccountLink(context.Background(), storage.UpstreamKeyAccountLinkRecord{
		SiteID:        "local",
		UpstreamKeyID: key.ID,
		AccountID:     10,
		AccountName:   "grouped",
	}); err != nil {
		t.Fatalf("SaveUpstreamKeyAccountLink returned error: %v", err)
	}

	signals := &recordingSignalSource{signals: map[int64]health.Signals{
		10: {SuccessCount: 3, ErrorCount: 1, P95LatencyMS: 900, P95TTFTMS: 200},
		11: {SuccessCount: 10},
	}}
	now := time.Date(2026, 7, 3, 11, 0, 0, 0, time.UTC)
	collector := &LocalCollector{
		Store: store,
		InventorySourceFactory: func(domain.Site) InventorySource {
			return staticInventorySource{snapshot: domain.AssetSnapshot{
				Accounts: []domain.AccountAsset{
					{RemoteID: 10, Name: "grouped", Email: "grouped@example.com", Platform: "openai", Type: "api_key", Status: "active", Schedulable: true, GroupIDs: []int64{1}},
					{RemoteID: 11, Name: "ungrouped", Platform: "openai", Type: "oauth", Status: "active", Schedulable: true},
				},
				Groups: []domain.GroupAsset{{RemoteID: 1, Name: "OpenAI Fast", Platform: "openai", Status: "active"}},
			}}
		},
		PassiveSignalSourceFactory: func(domain.Site) PassiveSignalSource {
			return signals
		},
		Now: func() time.Time { return now },
	}

	summary, err := collector.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect returned error: %v", err)
	}
	if summary.AccountCount != 1 || summary.GroupCount != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if len(signals.queries) != 1 || len(signals.queries[0].AccountIDs) != 1 || signals.queries[0].AccountIDs[0] != 10 {
		t.Fatalf("passive signal query = %+v, want only grouped account 10", signals.queries)
	}

	overview, ok, err := store.GetLatestOverviewSnapshot(context.Background(), "local")
	if err != nil || !ok {
		t.Fatalf("GetLatestOverviewSnapshot ok=%v err=%v", ok, err)
	}
	if overview.AccountCount != 1 || overview.ErrorRate != 0.25 {
		t.Fatalf("unexpected overview: %+v", overview)
	}
	accounts, ok, err := store.GetLatestAccountHealthSnapshot(context.Background(), "local")
	if err != nil || !ok {
		t.Fatalf("GetLatestAccountHealthSnapshot ok=%v err=%v", ok, err)
	}
	if len(accounts.Accounts) != 1 {
		t.Fatalf("accounts = %+v, want only grouped account", accounts.Accounts)
	}
	account := accounts.Accounts[0]
	if account.AccountID != 10 || account.Email != "grouped@example.com" || account.AuthType != "api_key" {
		t.Fatalf("unexpected account snapshot: %+v", account)
	}
	if math.Abs(account.CostCNYPerUSD-1.44) > 0.000001 {
		t.Fatalf("account cost = %v, want linked upstream key cost 1.44", account.CostCNYPerUSD)
	}
	latestBucket := account.Connectivity[len(account.Connectivity)-1]
	if len(account.Deductions) == 0 || latestBucket.SuccessCount != 0 || latestBucket.ErrorCount != 0 {
		t.Fatalf("account health details missing: %+v", account)
	}
	if len(account.Connectivity) != 30 {
		t.Fatalf("connectivity bucket count = %d, want 30", len(account.Connectivity))
	}
	if account.Source != "dispatch_strategy" || account.LastSampleAt != nil {
		t.Fatalf("account score source/sample = %s/%v, want dispatch score without passive sample", account.Source, account.LastSampleAt)
	}
	groups, ok, err := store.GetLatestGroupHealthSnapshot(context.Background(), "local")
	if err != nil || !ok {
		t.Fatalf("GetLatestGroupHealthSnapshot ok=%v err=%v", ok, err)
	}
	if len(groups.Groups) != 1 || groups.Groups[0].AuthTypeCounts["api_key"] != 1 {
		t.Fatalf("unexpected group snapshot: %+v", groups)
	}
}

func TestLocalCollectorMarksMonitoredAccountsAsProbeCandidates(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	local, err := domain.NewLocalSite(domain.LocalSiteInput{Name: "Local", BaseURL: "http://sub2api.local", AdminToken: "secret"})
	if err != nil {
		t.Fatalf("NewLocalSite returned error: %v", err)
	}
	if _, err := store.SaveLocalSite(context.Background(), local); err != nil {
		t.Fatalf("SaveLocalSite returned error: %v", err)
	}
	if _, err := store.SaveAccountControlState(context.Background(), storage.AccountControlStateRecord{
		SiteID:         "local",
		AccountID:      10,
		MonitorEnabled: true,
		ControlState:   control.ControlStateObserving,
	}); err != nil {
		t.Fatalf("SaveAccountControlState returned error: %v", err)
	}

	collector := &LocalCollector{
		Store: store,
		InventorySourceFactory: func(domain.Site) InventorySource {
			return staticInventorySource{snapshot: domain.AssetSnapshot{
				Accounts: []domain.AccountAsset{
					{RemoteID: 10, Name: "api-key", Platform: "openai", Type: "api_key", Status: "active", Schedulable: true, GroupIDs: []int64{1}},
					{RemoteID: 11, Name: "oauth", Platform: "openai", Type: "oauth", Status: "active", Schedulable: true, GroupIDs: []int64{1}},
				},
				Groups: []domain.GroupAsset{{RemoteID: 1, Name: "OpenAI Fast", Platform: "openai", Status: "active"}},
			}}
		},
		PassiveSignalSourceFactory: func(domain.Site) PassiveSignalSource {
			return &recordingSignalSource{signals: map[int64]health.Signals{}}
		},
		Now: func() time.Time { return time.Date(2026, 7, 3, 12, 0, 0, 0, time.UTC) },
	}
	if _, err := collector.Collect(context.Background()); err != nil {
		t.Fatalf("Collect returned error: %v", err)
	}

	accounts, ok, err := store.GetLatestAccountHealthSnapshot(context.Background(), "local")
	if err != nil || !ok {
		t.Fatalf("GetLatestAccountHealthSnapshot ok=%v err=%v", ok, err)
	}
	if len(accounts.Accounts) != 2 {
		t.Fatalf("accounts = %+v, want 2", accounts.Accounts)
	}
	byID := map[int64]storage.AccountHealthSnapshot{}
	for _, account := range accounts.Accounts {
		byID[account.AccountID] = account
	}
	if !byID[10].ProbeCandidate || byID[10].ProbeReason != "dispatch_control" {
		t.Fatalf("monitored account = %+v, want dispatch control probe candidate", byID[10])
	}
	if byID[11].ProbeCandidate {
		t.Fatalf("unmonitored account = %+v, want no probe candidate", byID[11])
	}
}

func TestLocalCollectorUsesLatestProbeRunForSnapshot(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	local, err := domain.NewLocalSite(domain.LocalSiteInput{Name: "Local", BaseURL: "http://sub2api.local", AdminToken: "secret"})
	if err != nil {
		t.Fatalf("NewLocalSite returned error: %v", err)
	}
	if _, err := store.SaveLocalSite(context.Background(), local); err != nil {
		t.Fatalf("SaveLocalSite returned error: %v", err)
	}
	now := time.Date(2026, 7, 3, 12, 0, 0, 0, time.UTC)
	if _, err := store.SaveAccountControlState(context.Background(), storage.AccountControlStateRecord{
		SiteID:         "local",
		AccountID:      10,
		MonitorEnabled: true,
		Managed:        true,
		ControlState:   control.ControlStateManagedHealthy,
	}); err != nil {
		t.Fatalf("SaveAccountControlState returned error: %v", err)
	}
	savedRun, err := store.SaveProbeRun(context.Background(), storage.ProbeRunRecord{
		SiteID:               "local",
		AccountID:            10,
		Status:               control.ProbeRunStatusPassed,
		SuccessCount:         1,
		FailureCount:         0,
		RequiredSuccessCount: 1,
		StartedAt:            now.Add(-10 * time.Second),
		FinishedAt:           now,
		Results: []storage.ProbeRunResultRecord{{
			Model:     "gpt-test",
			Status:    "success",
			LatencyMS: 120,
		}},
	})
	if err != nil {
		t.Fatalf("SaveProbeRun returned error: %v", err)
	} else if savedRun.ID == "" {
		t.Fatalf("SaveProbeRun did not assign ID: %+v", savedRun)
	}
	collector := &LocalCollector{
		Store: store,
		InventorySourceFactory: func(domain.Site) InventorySource {
			return staticInventorySource{snapshot: domain.AssetSnapshot{
				Accounts: []domain.AccountAsset{
					{RemoteID: 10, Name: "api-key", Platform: "openai", Type: "api_key", Status: "active", Schedulable: true, GroupIDs: []int64{1}},
				},
				Groups: []domain.GroupAsset{{RemoteID: 1, Name: "OpenAI Fast", Platform: "openai", Status: "active"}},
			}}
		},
		PassiveSignalSourceFactory: func(domain.Site) PassiveSignalSource {
			return &recordingSignalSource{signals: map[int64]health.Signals{}}
		},
		Now: func() time.Time { return now },
	}
	if _, err := collector.Collect(context.Background()); err != nil {
		t.Fatalf("Collect returned error: %v", err)
	}
	accounts, ok, err := store.GetLatestAccountHealthSnapshot(context.Background(), "local")
	if err != nil || !ok || len(accounts.Accounts) != 1 {
		t.Fatalf("GetLatestAccountHealthSnapshot ok=%v err=%v accounts=%+v", ok, err, accounts.Accounts)
	}
	account := accounts.Accounts[0]
	if account.LastProbeAt == nil || !account.LastProbeAt.Equal(now) {
		t.Fatalf("account snapshot last probe = %v, want latest ProbeRun finish time", account.LastProbeAt)
	}
	latestBucket := account.Connectivity[len(account.Connectivity)-1]
	if latestBucket.Status != "ok" || latestBucket.SuccessCount != 1 || latestBucket.LatencyMS != 120 {
		t.Fatalf("latest connectivity bucket = %+v, want latest ProbeRun result", latestBucket)
	}
}

type staticInventorySource struct {
	snapshot domain.AssetSnapshot
}

func (s staticInventorySource) FetchAssetSnapshot(context.Context) (domain.AssetSnapshot, error) {
	return s.snapshot, nil
}

type recordingSignalSource struct {
	signals map[int64]health.Signals
	queries []health.PassiveSignalQuery
}

func (s *recordingSignalSource) FetchPassiveSignals(_ context.Context, query health.PassiveSignalQuery) (map[int64]health.Signals, error) {
	s.queries = append(s.queries, query)
	return s.signals, nil
}
