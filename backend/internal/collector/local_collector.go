package collector

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/control"
	"github.com/FatBallFish/account_pool_console/backend/internal/dispatchscore"
	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/health"
	policyresolver "github.com/FatBallFish/account_pool_console/backend/internal/policy"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

type InventorySource interface {
	FetchAssetSnapshot(ctx context.Context) (domain.AssetSnapshot, error)
}

type PassiveSignalSource interface {
	FetchPassiveSignals(ctx context.Context, query health.PassiveSignalQuery) (map[int64]health.Signals, error)
}

type Store interface {
	GetLocalSite(ctx context.Context) (domain.LocalSite, bool, error)
	SaveInventory(ctx context.Context, siteID string, inventory domain.Inventory) error
	GetSchedulerSettings(ctx context.Context) (storage.SchedulerSettings, error)
	GetLatestProbeRun(ctx context.Context, siteID string, accountID int64) (storage.ProbeRunRecord, bool, error)
	GetAccountControlState(ctx context.Context, siteID string, accountID int64) (storage.AccountControlStateRecord, bool, error)
	ListMonitoringPolicies(ctx context.Context, siteID string) ([]storage.MonitoringPolicyRecord, error)
	ListUpstreamKeys(ctx context.Context, siteID string) ([]storage.UpstreamKeyRecord, error)
	ListUpstreamKeyAccountLinks(ctx context.Context, siteID string, upstreamKeyID string) ([]storage.UpstreamKeyAccountLinkRecord, error)
	SaveOverviewSnapshot(ctx context.Context, record storage.OverviewSnapshotRecord) error
	SaveAccountHealthSnapshot(ctx context.Context, record storage.AccountHealthSnapshotRecord) error
	SaveGroupHealthSnapshot(ctx context.Context, record storage.GroupHealthSnapshotRecord) error
	SaveEvent(ctx context.Context, event storage.EventRecord) (storage.SaveEventResult, error)
}

type InventorySourceFactory func(site domain.Site) InventorySource
type PassiveSignalSourceFactory func(site domain.Site) PassiveSignalSource

type LocalCollector struct {
	Store                      Store
	InventorySourceFactory     InventorySourceFactory
	PassiveSignalSourceFactory PassiveSignalSourceFactory
	Now                        func() time.Time
}

type Summary struct {
	SiteID       string  `json:"site_id"`
	AccountCount int     `json:"account_count"`
	GroupCount   int     `json:"group_count"`
	ErrorRate    float64 `json:"error_rate"`
}

func (c *LocalCollector) Collect(ctx context.Context) (Summary, error) {
	if c == nil || c.Store == nil {
		return Summary{}, fmt.Errorf("collector store is required")
	}
	local, ok, err := c.Store.GetLocalSite(ctx)
	if err != nil {
		return Summary{}, err
	}
	if !ok {
		return Summary{}, fmt.Errorf("local site not configured")
	}
	site := domain.Site{
		ID:         local.ID,
		Name:       local.Name,
		BaseURL:    local.BaseURL,
		AdminToken: local.AdminToken,
		Role:       domain.SiteRoleLocal,
		Status:     local.Status,
		LastSyncAt: local.LastSyncAt,
		CreatedAt:  local.CreatedAt,
		UpdatedAt:  local.UpdatedAt,
	}
	now := c.now()

	inventory, err := c.fetchInventory(ctx, site)
	if err != nil {
		_, _ = c.Store.SaveEvent(ctx, storage.EventRecord{
			SiteID:    site.ID,
			Level:     "error",
			EventType: "local_collection_failed",
			Title:     "本地采集失败",
			Message:   err.Error(),
			CreatedAt: now,
		})
		return Summary{}, err
	}
	if err := c.Store.SaveInventory(ctx, site.ID, inventory); err != nil {
		return Summary{}, err
	}

	groupedAccounts := filterGroupedAccounts(inventory.Accounts)
	settings := c.schedulerSettings(ctx)
	signals := c.fetchPassiveSignals(ctx, site, groupedAccounts, settings, now)
	probeRuns := c.latestProbeRuns(ctx, site.ID, groupedAccounts)
	controlStates := c.accountControlStates(ctx, site.ID, groupedAccounts)
	policies := c.monitoringPolicies(ctx, site.ID)
	costs := c.accountCosts(ctx, site.ID, groupedAccounts)
	overview := buildOverviewSnapshot(site.ID, groupedAccounts, signals, now)
	accounts := buildAccountSnapshots(site.ID, groupedAccounts, inventory.Groups, controlStates, probeRuns, costs, policies, now)
	groups := buildGroupSnapshots(site.ID, inventory.Groups, groupedAccounts, accounts, now)

	if err := c.Store.SaveOverviewSnapshot(ctx, overview); err != nil {
		return Summary{}, err
	}
	if err := c.Store.SaveAccountHealthSnapshot(ctx, accounts); err != nil {
		return Summary{}, err
	}
	if err := c.Store.SaveGroupHealthSnapshot(ctx, groups); err != nil {
		return Summary{}, err
	}
	_, _ = c.Store.SaveEvent(ctx, storage.EventRecord{
		SiteID:    site.ID,
		Level:     "info",
		EventType: "local_collection_completed",
		Title:     "本地采集完成",
		Message:   fmt.Sprintf("采集 %d 个分组内账号、%d 个分组", len(groupedAccounts), len(inventory.Groups)),
		Payload: map[string]any{
			"account_count": len(groupedAccounts),
			"group_count":   len(inventory.Groups),
			"error_rate":    overview.ErrorRate,
		},
		CreatedAt: now,
	})
	return Summary{
		SiteID:       site.ID,
		AccountCount: len(groupedAccounts),
		GroupCount:   len(inventory.Groups),
		ErrorRate:    overview.ErrorRate,
	}, nil
}

func (c *LocalCollector) fetchInventory(ctx context.Context, site domain.Site) (domain.Inventory, error) {
	if c.InventorySourceFactory == nil {
		return domain.Inventory{}, fmt.Errorf("inventory source factory is not configured")
	}
	source := c.InventorySourceFactory(site)
	if source == nil {
		return domain.Inventory{}, fmt.Errorf("inventory source is not configured")
	}
	snapshot, err := source.FetchAssetSnapshot(ctx)
	if err != nil {
		return domain.Inventory{}, err
	}
	return domain.BuildInventory(snapshot), nil
}

func (c *LocalCollector) fetchPassiveSignals(ctx context.Context, site domain.Site, accounts []domain.AccountMirror, settings storage.SchedulerSettings, now time.Time) map[int64]health.Signals {
	if c.PassiveSignalSourceFactory == nil || len(accounts) == 0 {
		return map[int64]health.Signals{}
	}
	source := c.PassiveSignalSourceFactory(site)
	if source == nil {
		return map[int64]health.Signals{}
	}
	accountIDs := make([]int64, 0, len(accounts))
	for _, account := range accounts {
		accountIDs = append(accountIDs, account.RemoteID)
	}
	window := time.Duration(settings.PassiveWindowSeconds) * time.Second
	signals, err := source.FetchPassiveSignals(ctx, health.PassiveSignalQuery{
		AccountIDs: accountIDs,
		StartTime:  now.Add(-window),
		EndTime:    now,
	})
	if err != nil || signals == nil {
		return map[int64]health.Signals{}
	}
	return signals
}

func (c *LocalCollector) schedulerSettings(ctx context.Context) storage.SchedulerSettings {
	settings, err := c.Store.GetSchedulerSettings(ctx)
	if err != nil {
		return storage.DefaultSchedulerSettings()
	}
	return settings
}

func (c *LocalCollector) latestProbeRuns(ctx context.Context, siteID string, accounts []domain.AccountMirror) map[int64]storage.ProbeRunRecord {
	out := map[int64]storage.ProbeRunRecord{}
	for _, account := range accounts {
		record, ok, err := c.Store.GetLatestProbeRun(ctx, siteID, account.RemoteID)
		if err == nil && ok {
			out[account.RemoteID] = record
		}
	}
	return out
}

func (c *LocalCollector) accountControlStates(ctx context.Context, siteID string, accounts []domain.AccountMirror) map[int64]storage.AccountControlStateRecord {
	out := map[int64]storage.AccountControlStateRecord{}
	for _, account := range accounts {
		record, ok, err := c.Store.GetAccountControlState(ctx, siteID, account.RemoteID)
		if err == nil && ok {
			out[account.RemoteID] = record
		}
	}
	return out
}

func (c *LocalCollector) monitoringPolicies(ctx context.Context, siteID string) []storage.MonitoringPolicyRecord {
	policies, err := c.Store.ListMonitoringPolicies(ctx, siteID)
	if err != nil {
		return nil
	}
	return policies
}

func (c *LocalCollector) accountCosts(ctx context.Context, siteID string, accounts []domain.AccountMirror) map[int64]float64 {
	keys, err := c.Store.ListUpstreamKeys(ctx, siteID)
	if err != nil {
		return map[int64]float64{}
	}
	costByGroup := map[int64]float64{}
	for _, key := range keys {
		if key.GroupID > 0 && key.CostCNYPerUSD > 0 {
			if current, ok := costByGroup[key.GroupID]; !ok || key.CostCNYPerUSD < current {
				costByGroup[key.GroupID] = key.CostCNYPerUSD
			}
		}
	}
	costByAccount := map[int64]float64{}
	for _, key := range keys {
		if key.CostCNYPerUSD <= 0 {
			continue
		}
		links, err := c.Store.ListUpstreamKeyAccountLinks(ctx, siteID, key.ID)
		if err != nil {
			continue
		}
		for _, link := range links {
			if link.Status != "" && link.Status != "linked" && link.Status != "synced" {
				continue
			}
			if current, ok := costByAccount[link.AccountID]; !ok || key.CostCNYPerUSD < current {
				costByAccount[link.AccountID] = key.CostCNYPerUSD
			}
		}
	}
	for _, account := range accounts {
		if _, ok := costByAccount[account.RemoteID]; ok {
			continue
		}
		for _, groupID := range account.GroupIDs {
			if cost, ok := costByGroup[groupID]; ok {
				if current, exists := costByAccount[account.RemoteID]; !exists || cost < current {
					costByAccount[account.RemoteID] = cost
				}
			}
		}
	}
	return costByAccount
}

func (c *LocalCollector) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func filterGroupedAccounts(accounts []domain.AccountMirror) []domain.AccountMirror {
	out := make([]domain.AccountMirror, 0, len(accounts))
	for _, account := range accounts {
		if len(account.GroupIDs) == 0 {
			continue
		}
		out = append(out, account)
	}
	return out
}

func buildOverviewSnapshot(siteID string, accounts []domain.AccountMirror, signals map[int64]health.Signals, now time.Time) storage.OverviewSnapshotRecord {
	success, errors := signalTotals(accounts, signals)
	total := success + errors
	errorRate := 0.0
	if total > 0 {
		errorRate = float64(errors) / float64(total)
	}
	return storage.OverviewSnapshotRecord{
		SiteID:       siteID,
		GeneratedAt:  now,
		AccountCount: len(accounts),
		ErrorRate:    errorRate,
	}
}

func buildAccountSnapshots(siteID string, accounts []domain.AccountMirror, groups []domain.GroupMirror, states map[int64]storage.AccountControlStateRecord, probeRuns map[int64]storage.ProbeRunRecord, costs map[int64]float64, policies []storage.MonitoringPolicyRecord, now time.Time) storage.AccountHealthSnapshotRecord {
	groupByID := map[int64]domain.GroupMirror{}
	for _, group := range groups {
		groupByID[group.RemoteID] = group
	}
	out := storage.AccountHealthSnapshotRecord{
		SiteID:      siteID,
		GeneratedAt: now,
		Accounts:    make([]storage.AccountHealthSnapshot, 0, len(accounts)),
	}
	for _, account := range accounts {
		state, hasState := states[account.RemoteID]
		run, hasRun := probeRuns[account.RemoteID]
		policy := controlPolicyForAccount(siteID, account, policies)
		result := dispatchscore.Evaluate(account, state, hasState, run, hasRun, policy)
		connectivity := connectivityFromProbeRun(now, run, hasRun)
		lastProbeAt := latestProbeRunAt(run, hasRun)
		out.Accounts = append(out.Accounts, storage.AccountHealthSnapshot{
			AccountID:      account.RemoteID,
			Name:           account.Name,
			Email:          account.Email,
			Platform:       account.Platform,
			AuthType:       normalizeAuthType(account.Type),
			Status:         account.Status,
			Schedulable:    account.Schedulable,
			Score:          result.Score,
			HealthState:    result.HealthState,
			Source:         result.Source,
			Groups:         accountGroupRefs(account.GroupIDs, groupByID),
			Deductions:     result.Deductions,
			Connectivity:   connectivity,
			LastSampleAt:   nil,
			LastProbeAt:    lastProbeAt,
			ProbeCandidate: hasState && state.MonitorEnabled,
			ProbeReason:    "dispatch_control",
			CostCNYPerUSD:  costs[account.RemoteID],
		})
	}
	return out
}

func latestProbeRunAt(run storage.ProbeRunRecord, ok bool) *time.Time {
	if !ok {
		return nil
	}
	value := run.FinishedAt
	if value.IsZero() {
		value = run.StartedAt
	}
	if value.IsZero() {
		value = run.CreatedAt
	}
	if value.IsZero() {
		return nil
	}
	return &value
}

func connectivityFromProbeRun(now time.Time, run storage.ProbeRunRecord, ok bool) []storage.ConnectivityBucket {
	out := make([]storage.ConnectivityBucket, 0, 30)
	start := now.Truncate(time.Minute).Add(-29 * time.Minute)
	for i := 0; i < 30; i++ {
		out = append(out, storage.ConnectivityBucket{
			BucketStart: start.Add(time.Duration(i) * time.Minute),
			Status:      "no_traffic",
		})
	}
	if !ok {
		return out
	}
	bucketTime := run.FinishedAt
	if bucketTime.IsZero() {
		bucketTime = run.StartedAt
	}
	if bucketTime.IsZero() {
		bucketTime = now
	}
	status := "error"
	if run.Status == control.ProbeRunStatusPassed {
		status = "ok"
	}
	out[len(out)-1] = storage.ConnectivityBucket{
		BucketStart:  bucketTime.Truncate(time.Minute),
		Status:       status,
		SuccessCount: run.SuccessCount,
		ErrorCount:   run.FailureCount,
		ProbeCount:   len(run.Results),
		LatencyMS:    maxProbeRunLatency(run),
	}
	return out
}

func maxProbeRunLatency(run storage.ProbeRunRecord) int {
	maxLatency := 0
	for _, result := range run.Results {
		if result.LatencyMS > maxLatency {
			maxLatency = result.LatencyMS
		}
	}
	return maxLatency
}

func controlPolicyForAccount(siteID string, account domain.AccountMirror, policies []storage.MonitoringPolicyRecord) control.ControlPolicy {
	resolved, _ := policyresolver.ResolveMonitoringPolicy(policies, policyresolver.Context{
		SiteID:    siteID,
		Platform:  account.Platform,
		GroupIDs:  append([]int64(nil), account.GroupIDs...),
		AccountID: account.RemoteID,
	})
	policy := control.ControlPolicyFromRecord(resolved)
	policy.SiteID = siteID
	policy.AccountID = account.RemoteID
	return policy
}

func buildGroupSnapshots(siteID string, groups []domain.GroupMirror, accounts []domain.AccountMirror, accountSnapshots storage.AccountHealthSnapshotRecord, now time.Time) storage.GroupHealthSnapshotRecord {
	out := storage.GroupHealthSnapshotRecord{
		SiteID:      siteID,
		GeneratedAt: now,
		Groups:      make([]storage.GroupHealthSnapshot, 0, len(groups)),
	}
	snapshotByAccount := map[int64]storage.AccountHealthSnapshot{}
	for _, account := range accountSnapshots.Accounts {
		snapshotByAccount[account.AccountID] = account
	}
	accountsByGroup := map[int64][]domain.AccountMirror{}
	for _, account := range accounts {
		for _, groupID := range account.GroupIDs {
			accountsByGroup[groupID] = append(accountsByGroup[groupID], account)
		}
	}
	for _, group := range groups {
		groupAccounts := accountsByGroup[group.RemoteID]
		authCounts := map[string]int{}
		scoreTotal := 0.0
		abnormal := 0
		success := 0
		errors := 0
		for _, account := range groupAccounts {
			authCounts[normalizeAuthType(account.Type)]++
			snapshot := snapshotByAccount[account.RemoteID]
			scoreTotal += snapshot.Score
			if snapshot.HealthState != "healthy" && snapshot.HealthState != "degraded" {
				abnormal++
			}
			if len(snapshot.Connectivity) > 0 {
				latest := snapshot.Connectivity[len(snapshot.Connectivity)-1]
				success += latest.SuccessCount
				errors += latest.ErrorCount
			}
		}
		score := 0.0
		if len(groupAccounts) > 0 {
			score = scoreTotal / float64(len(groupAccounts))
		}
		total := success + errors
		errorRate := 0.0
		if total > 0 {
			errorRate = float64(errors) / float64(total)
		}
		out.Groups = append(out.Groups, storage.GroupHealthSnapshot{
			GroupID:        group.RemoteID,
			GroupName:      group.Name,
			Platform:       group.Platform,
			Score:          score,
			ErrorRate:      errorRate,
			Concurrency:    success + errors,
			AccountCount:   len(groupAccounts),
			AbnormalCount:  abnormal,
			AuthTypeCounts: authCounts,
		})
	}
	return out
}

func accountGroupRefs(groupIDs []int64, groupByID map[int64]domain.GroupMirror) []storage.AccountGroupRef {
	out := make([]storage.AccountGroupRef, 0, len(groupIDs))
	for _, groupID := range groupIDs {
		group := groupByID[groupID]
		out = append(out, storage.AccountGroupRef{GroupID: groupID, GroupName: group.Name})
	}
	return out
}

func signalTotals(accounts []domain.AccountMirror, signals map[int64]health.Signals) (int, int) {
	success := 0
	errors := 0
	for _, account := range accounts {
		signal := signals[account.RemoteID]
		success += signal.SuccessCount
		errors += signal.ErrorCount
	}
	return success, errors
}

func normalizeAuthType(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	switch value {
	case "", "unknown":
		return "unknown"
	case "api", "apikey", "api-key", "api_key":
		return "api_key"
	case "oauth", "oauth2":
		return "oauth"
	case "setup", "setup-token", "setup_token":
		return "setup_token"
	default:
		return value
	}
}
