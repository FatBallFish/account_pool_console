package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	_ "modernc.org/sqlite"
)

type SQLiteStore struct {
	db *sql.DB
	mu sync.Mutex
}

func NewSQLiteStore(path string) (*SQLiteStore, error) {
	if path == "" {
		return nil, fmt.Errorf("store path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	store := &SQLiteStore{db: db}
	if err := store.init(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

func (s *SQLiteStore) init() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS pool_state (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  payload TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
`)
	if err != nil {
		return err
	}
	state, err := s.load()
	if err != nil {
		return err
	}
	if state.NextID == 0 {
		state.NextID = 1
		return s.save(state)
	}
	return nil
}

func (s *SQLiteStore) SaveLocalSite(_ context.Context, site domain.LocalSite) (domain.LocalSite, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return domain.LocalSite{}, err
	}
	now := time.Now()
	site.ID = "local"
	if site.CreatedAt.IsZero() {
		site.CreatedAt = now
	}
	site.UpdatedAt = now
	site.AdminTokenConfigured = site.AdminToken != ""
	state.LocalSite = &site
	if err := s.save(state); err != nil {
		return domain.LocalSite{}, err
	}
	return site, nil
}

func (s *SQLiteStore) GetLocalSite(_ context.Context) (domain.LocalSite, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return domain.LocalSite{}, false, err
	}
	if state.LocalSite == nil {
		site, ok := localSiteFromLegacySites(state.Sites)
		return site, ok, nil
	}
	return *state.LocalSite, true, nil
}

func (s *SQLiteStore) DeleteLocalSite(_ context.Context) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return false, err
	}
	if state.LocalSite == nil {
		return false, nil
	}
	state.LocalSite = nil
	state.Sites = nil
	delete(state.Inventories, "local")
	delete(state.OverviewSnapshots, "local")
	delete(state.AccountSnapshots, "local")
	delete(state.GroupSnapshots, "local")
	return true, s.save(state)
}

func (s *SQLiteStore) CreateUpstreamSite(_ context.Context, site domain.UpstreamSite) (domain.UpstreamSite, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return domain.UpstreamSite{}, err
	}
	site.ID = fmt.Sprintf("upstream_%d", state.NextID)
	state.NextID++
	now := time.Now()
	if site.CreatedAt.IsZero() {
		site.CreatedAt = now
	}
	site.UpdatedAt = now
	site.PasswordConfigured = site.Password != ""
	if site.NextSyncAt == nil && site.SyncEnabled {
		next := now.Add(time.Duration(site.SyncIntervalSeconds) * time.Second)
		site.NextSyncAt = &next
	}
	state.UpstreamSites = append(state.UpstreamSites, site)
	if err := s.save(state); err != nil {
		return domain.UpstreamSite{}, err
	}
	return site, nil
}

func (s *SQLiteStore) UpdateUpstreamSite(_ context.Context, site domain.UpstreamSite) (domain.UpstreamSite, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return domain.UpstreamSite{}, err
	}
	for index := range state.UpstreamSites {
		if state.UpstreamSites[index].ID == site.ID {
			if site.CreatedAt.IsZero() {
				site.CreatedAt = state.UpstreamSites[index].CreatedAt
			}
			site.UpdatedAt = time.Now()
			site.PasswordConfigured = site.Password != ""
			state.UpstreamSites[index] = site
			if err := s.save(state); err != nil {
				return domain.UpstreamSite{}, err
			}
			return site, nil
		}
	}
	return domain.UpstreamSite{}, fmt.Errorf("upstream site not found")
}

func (s *SQLiteStore) GetUpstreamSite(_ context.Context, siteID string) (domain.UpstreamSite, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return domain.UpstreamSite{}, false, err
	}
	for _, site := range state.UpstreamSites {
		if site.ID == siteID {
			return site, true, nil
		}
	}
	return domain.UpstreamSite{}, false, nil
}

func (s *SQLiteStore) ListUpstreamSites(_ context.Context) ([]domain.UpstreamSite, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return nil, err
	}
	return append([]domain.UpstreamSite(nil), state.UpstreamSites...), nil
}

func (s *SQLiteStore) DeleteUpstreamSite(_ context.Context, siteID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return false, err
	}
	next := state.UpstreamSites[:0]
	deleted := false
	for _, site := range state.UpstreamSites {
		if site.ID == siteID {
			deleted = true
			continue
		}
		next = append(next, site)
	}
	if !deleted {
		return false, nil
	}
	state.UpstreamSites = next
	delete(state.UpstreamGroups, siteID)
	delete(state.UpstreamAPIKeys, siteID)
	delete(state.UpstreamBalances, siteID)
	return true, s.save(state)
}

func (s *SQLiteStore) SaveUpstreamGroups(_ context.Context, siteID string, groups []domain.UpstreamGroup) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return err
	}
	if state.UpstreamGroups == nil {
		state.UpstreamGroups = map[string][]domain.UpstreamGroup{}
	}
	now := time.Now()
	for index := range groups {
		if groups[index].ID == "" {
			groups[index].ID = fmt.Sprintf("%s:group:%s", siteID, groups[index].RemoteGroupID)
		}
		if groups[index].FirstSeenAt.IsZero() {
			groups[index].FirstSeenAt = now
		}
		if groups[index].LastSeenAt.IsZero() {
			groups[index].LastSeenAt = now
		}
		groups[index].UpdatedAt = now
	}
	state.UpstreamGroups[siteID] = append([]domain.UpstreamGroup(nil), groups...)
	return s.save(state)
}

func (s *SQLiteStore) ListUpstreamGroups(_ context.Context, siteID string) ([]domain.UpstreamGroup, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return nil, err
	}
	return append([]domain.UpstreamGroup(nil), state.UpstreamGroups[siteID]...), nil
}

func (s *SQLiteStore) SaveUpstreamAPIKeys(_ context.Context, siteID string, keys []domain.UpstreamAPIKey) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return err
	}
	if state.UpstreamAPIKeys == nil {
		state.UpstreamAPIKeys = map[string][]domain.UpstreamAPIKey{}
	}
	now := time.Now()
	for index := range keys {
		if keys[index].ID == "" {
			keys[index].ID = fmt.Sprintf("%s:key:%s", siteID, keys[index].RemoteKeyID)
		}
		if keys[index].FirstSeenAt.IsZero() {
			keys[index].FirstSeenAt = now
		}
		if keys[index].LastSeenAt.IsZero() {
			keys[index].LastSeenAt = now
		}
		keys[index].UpdatedAt = now
	}
	state.UpstreamAPIKeys[siteID] = append([]domain.UpstreamAPIKey(nil), keys...)
	return s.save(state)
}

func (s *SQLiteStore) ListUpstreamAPIKeys(_ context.Context, siteID string) ([]domain.UpstreamAPIKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return nil, err
	}
	return append([]domain.UpstreamAPIKey(nil), state.UpstreamAPIKeys[siteID]...), nil
}

func (s *SQLiteStore) SaveUpstreamBalanceSnapshot(_ context.Context, snapshot domain.UpstreamBalanceSnapshot) (domain.UpstreamBalanceSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return domain.UpstreamBalanceSnapshot{}, err
	}
	if state.UpstreamBalances == nil {
		state.UpstreamBalances = map[string][]domain.UpstreamBalanceSnapshot{}
	}
	if snapshot.ID == "" {
		snapshot.ID = fmt.Sprintf("upstream_balance_%d", state.NextID)
		state.NextID++
	}
	if snapshot.CapturedAt.IsZero() {
		snapshot.CapturedAt = time.Now()
	}
	state.UpstreamBalances[snapshot.UpstreamSiteID] = append(state.UpstreamBalances[snapshot.UpstreamSiteID], snapshot)
	if err := s.save(state); err != nil {
		return domain.UpstreamBalanceSnapshot{}, err
	}
	return snapshot, nil
}

func (s *SQLiteStore) GetLatestUpstreamBalance(_ context.Context, siteID string) (domain.UpstreamBalanceSnapshot, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return domain.UpstreamBalanceSnapshot{}, false, err
	}
	items := state.UpstreamBalances[siteID]
	if len(items) == 0 {
		return domain.UpstreamBalanceSnapshot{}, false, nil
	}
	return items[len(items)-1], true, nil
}

func (s *SQLiteStore) SaveSchedulerSettings(_ context.Context, settings SchedulerSettings) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return err
	}
	state.SchedulerSettings = normalizeSchedulerSettings(settings)
	return s.save(state)
}

func (s *SQLiteStore) GetSchedulerSettings(_ context.Context) (SchedulerSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return SchedulerSettings{}, err
	}
	return normalizeSchedulerSettings(state.SchedulerSettings), nil
}

func (s *SQLiteStore) load() (fileState, error) {
	var payload string
	err := s.db.QueryRow(`SELECT payload FROM pool_state WHERE id = 1`).Scan(&payload)
	if err != nil {
		if err == sql.ErrNoRows {
			return emptyState(), nil
		}
		return fileState{}, err
	}
	var state fileState
	if err := json.Unmarshal([]byte(payload), &state); err != nil {
		return fileState{}, err
	}
	normalizeState(&state)
	return state, nil
}

func (s *SQLiteStore) save(state fileState) error {
	normalizeState(&state)
	content, err := json.Marshal(state)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
INSERT INTO pool_state (id, payload, updated_at) VALUES (1, ?, ?)
ON CONFLICT(id) DO UPDATE SET payload = excluded.payload, updated_at = excluded.updated_at
`, string(content), time.Now().Format(time.RFC3339Nano))
	return err
}

func emptyState() fileState {
	return fileState{
		NextID:            1,
		Inventories:       map[string]InventoryRecord{},
		ProbeResults:      map[string]ProbeRecord{},
		ProbeRuns:         map[string]ProbeRunRecord{},
		DecisionPlans:     map[string]DecisionPlanRecord{},
		Events:            []EventRecord{},
		ActuatorRuns:      map[string]ActuatorRunRecord{},
		ActuatorKeys:      map[string]string{},
		RestoreSchedules:  map[string]RestoreScheduleRecord{},
		UpstreamKeys:      map[string]UpstreamKeyRecord{},
		UpstreamKeyLinks:  map[string]UpstreamKeyAccountLinkRecord{},
		CostSnapshots:     []CostSnapshotRecord{},
		BalanceSamples:    []BalanceSampleRecord{},
		Policies:          map[string]MonitoringPolicyRecord{},
		AlertChannels:     map[string]AlertChannelRecord{},
		AlertDeliveries:   []AlertDeliveryRecord{},
		AccountControls:   map[string]AccountControlStateRecord{},
		UpstreamGroups:    map[string][]domain.UpstreamGroup{},
		UpstreamAPIKeys:   map[string][]domain.UpstreamAPIKey{},
		UpstreamBalances:  map[string][]domain.UpstreamBalanceSnapshot{},
		SchedulerSettings: DefaultSchedulerSettings(),
		OverviewSnapshots: map[string]OverviewSnapshotRecord{},
		AccountSnapshots:  map[string]AccountHealthSnapshotRecord{},
		GroupSnapshots:    map[string]GroupHealthSnapshotRecord{},
	}
}

func normalizeState(state *fileState) {
	if state.NextID == 0 {
		state.NextID = 1
	}
	if state.Inventories == nil {
		state.Inventories = map[string]InventoryRecord{}
	}
	if state.ProbeResults == nil {
		state.ProbeResults = map[string]ProbeRecord{}
	}
	if state.ProbeRuns == nil {
		state.ProbeRuns = map[string]ProbeRunRecord{}
	}
	if state.DecisionPlans == nil {
		state.DecisionPlans = map[string]DecisionPlanRecord{}
	}
	if state.Events == nil {
		state.Events = []EventRecord{}
	}
	if state.ActuatorRuns == nil {
		state.ActuatorRuns = map[string]ActuatorRunRecord{}
	}
	if state.ActuatorKeys == nil {
		state.ActuatorKeys = map[string]string{}
	}
	if state.RestoreSchedules == nil {
		state.RestoreSchedules = map[string]RestoreScheduleRecord{}
	}
	if state.UpstreamKeys == nil {
		state.UpstreamKeys = map[string]UpstreamKeyRecord{}
	}
	if state.UpstreamKeyLinks == nil {
		state.UpstreamKeyLinks = map[string]UpstreamKeyAccountLinkRecord{}
	}
	if state.CostSnapshots == nil {
		state.CostSnapshots = []CostSnapshotRecord{}
	}
	if state.BalanceSamples == nil {
		state.BalanceSamples = []BalanceSampleRecord{}
	}
	if state.Policies == nil {
		state.Policies = map[string]MonitoringPolicyRecord{}
	}
	if state.AlertChannels == nil {
		state.AlertChannels = map[string]AlertChannelRecord{}
	}
	if state.AlertDeliveries == nil {
		state.AlertDeliveries = []AlertDeliveryRecord{}
	}
	if state.AccountControls == nil {
		state.AccountControls = map[string]AccountControlStateRecord{}
	}
	if state.UpstreamGroups == nil {
		state.UpstreamGroups = map[string][]domain.UpstreamGroup{}
	}
	if state.UpstreamAPIKeys == nil {
		state.UpstreamAPIKeys = map[string][]domain.UpstreamAPIKey{}
	}
	if state.UpstreamBalances == nil {
		state.UpstreamBalances = map[string][]domain.UpstreamBalanceSnapshot{}
	}
	state.SchedulerSettings = normalizeSchedulerSettings(state.SchedulerSettings)
	if state.OverviewSnapshots == nil {
		state.OverviewSnapshots = map[string]OverviewSnapshotRecord{}
	}
	if state.AccountSnapshots == nil {
		state.AccountSnapshots = map[string]AccountHealthSnapshotRecord{}
	}
	if state.GroupSnapshots == nil {
		state.GroupSnapshots = map[string]GroupHealthSnapshotRecord{}
	}
}

func localSiteFromLegacySites(sites []domain.Site) (domain.LocalSite, bool) {
	for _, site := range sites {
		if site.Role != domain.SiteRoleUpstream {
			return domain.LocalSite{
				ID:                   "local",
				Name:                 site.Name,
				BaseURL:              site.BaseURL,
				AdminToken:           site.AdminToken,
				AdminTokenConfigured: site.AdminToken != "",
				Status:               site.Status,
				LastSyncAt:           site.LastSyncAt,
				CreatedAt:            site.CreatedAt,
				UpdatedAt:            site.UpdatedAt,
			}, true
		}
	}
	return domain.LocalSite{}, false
}

func (s *SQLiteStore) CreateSite(_ context.Context, site domain.Site) (domain.Site, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return domain.Site{}, err
	}
	site.ID = fmt.Sprintf("site_%d", state.NextID)
	state.NextID++
	now := time.Now()
	if site.CreatedAt.IsZero() {
		site.CreatedAt = now
	}
	site.UpdatedAt = now
	state.Sites = append(state.Sites, site)
	if err := s.save(state); err != nil {
		return domain.Site{}, err
	}
	return site, nil
}

func (s *SQLiteStore) ListSites(_ context.Context) ([]domain.Site, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return nil, err
	}
	return append([]domain.Site(nil), state.Sites...), nil
}

func (s *SQLiteStore) GetSite(_ context.Context, siteID string) (domain.Site, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return domain.Site{}, false, err
	}
	for _, site := range state.Sites {
		if site.ID == siteID {
			return site, true, nil
		}
	}
	return domain.Site{}, false, nil
}

func (s *SQLiteStore) DeleteSite(_ context.Context, siteID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	siteID = strings.TrimSpace(siteID)
	if siteID == "" {
		return false, nil
	}
	state, err := s.load()
	if err != nil {
		return false, err
	}
	nextSites := state.Sites[:0]
	deleted := false
	for _, site := range state.Sites {
		if site.ID == siteID {
			deleted = true
			continue
		}
		nextSites = append(nextSites, site)
	}
	if !deleted {
		return false, nil
	}
	state.Sites = nextSites
	delete(state.Inventories, siteID)
	delete(state.OverviewSnapshots, siteID)
	delete(state.AccountSnapshots, siteID)
	delete(state.GroupSnapshots, siteID)
	for key, record := range state.ProbeResults {
		if record.SiteID == siteID {
			delete(state.ProbeResults, key)
		}
	}
	for key, record := range state.DecisionPlans {
		if record.SiteID == siteID {
			delete(state.DecisionPlans, key)
		}
	}
	state.Events = filterBySite(state.Events, siteID, func(record EventRecord) string { return record.SiteID })
	for key, record := range state.ActuatorRuns {
		if record.SiteID == siteID {
			delete(state.ActuatorRuns, key)
		}
	}
	for key, record := range state.RestoreSchedules {
		if record.SiteID == siteID {
			delete(state.RestoreSchedules, key)
		}
	}
	for key, record := range state.UpstreamKeys {
		if record.SiteID == siteID {
			delete(state.UpstreamKeys, key)
		}
	}
	for key, record := range state.UpstreamKeyLinks {
		if record.SiteID == siteID {
			delete(state.UpstreamKeyLinks, key)
		}
	}
	state.BalanceSamples = filterBySite(state.BalanceSamples, siteID, func(record BalanceSampleRecord) string { return record.SiteID })
	for key, record := range state.Policies {
		if record.SiteID == siteID {
			delete(state.Policies, key)
		}
	}
	for key, record := range state.AlertChannels {
		if record.SiteID == siteID {
			delete(state.AlertChannels, key)
		}
	}
	state.AlertDeliveries = filterBySite(state.AlertDeliveries, siteID, func(record AlertDeliveryRecord) string { return record.SiteID })
	return true, s.save(state)
}

func (s *SQLiteStore) SaveInventory(_ context.Context, siteID string, inventory domain.Inventory) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return err
	}
	if state.Inventories == nil {
		state.Inventories = map[string]InventoryRecord{}
	}
	now := time.Now()
	state.Inventories[siteID] = InventoryRecord{
		SiteID:    siteID,
		SyncedAt:  now,
		Inventory: inventory,
	}
	for i := range state.Sites {
		if state.Sites[i].ID == siteID {
			state.Sites[i].LastSyncAt = &now
			state.Sites[i].UpdatedAt = now
			break
		}
	}
	return s.save(state)
}

func (s *SQLiteStore) GetLatestInventory(_ context.Context, siteID string) (InventoryRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return InventoryRecord{}, false, err
	}
	record, ok := state.Inventories[siteID]
	return record, ok, nil
}

func (s *SQLiteStore) SaveOverviewSnapshot(_ context.Context, record OverviewSnapshotRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if record.SiteID == "" {
		return fmt.Errorf("site ID is required")
	}
	if record.GeneratedAt.IsZero() {
		record.GeneratedAt = time.Now()
	}
	state, err := s.load()
	if err != nil {
		return err
	}
	state.OverviewSnapshots[record.SiteID] = record
	return s.save(state)
}

func (s *SQLiteStore) GetLatestOverviewSnapshot(_ context.Context, siteID string) (OverviewSnapshotRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return OverviewSnapshotRecord{}, false, err
	}
	record, ok := state.OverviewSnapshots[siteID]
	return record, ok, nil
}

func (s *SQLiteStore) SaveAccountHealthSnapshot(_ context.Context, record AccountHealthSnapshotRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if record.SiteID == "" {
		return fmt.Errorf("site ID is required")
	}
	if record.GeneratedAt.IsZero() {
		record.GeneratedAt = time.Now()
	}
	state, err := s.load()
	if err != nil {
		return err
	}
	state.AccountSnapshots[record.SiteID] = record
	return s.save(state)
}

func (s *SQLiteStore) GetLatestAccountHealthSnapshot(_ context.Context, siteID string) (AccountHealthSnapshotRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return AccountHealthSnapshotRecord{}, false, err
	}
	record, ok := state.AccountSnapshots[siteID]
	return record, ok, nil
}

func (s *SQLiteStore) SaveGroupHealthSnapshot(_ context.Context, record GroupHealthSnapshotRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if record.SiteID == "" {
		return fmt.Errorf("site ID is required")
	}
	if record.GeneratedAt.IsZero() {
		record.GeneratedAt = time.Now()
	}
	state, err := s.load()
	if err != nil {
		return err
	}
	state.GroupSnapshots[record.SiteID] = record
	return s.save(state)
}

func (s *SQLiteStore) GetLatestGroupHealthSnapshot(_ context.Context, siteID string) (GroupHealthSnapshotRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return GroupHealthSnapshotRecord{}, false, err
	}
	record, ok := state.GroupSnapshots[siteID]
	return record, ok, nil
}

func (s *SQLiteStore) SaveProbeResult(_ context.Context, record ProbeRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if record.SiteID == "" {
		return fmt.Errorf("site ID is required")
	}
	if record.AccountID <= 0 {
		return fmt.Errorf("account ID is required")
	}
	if record.CheckedAt.IsZero() {
		record.CheckedAt = time.Now()
	}
	state, err := s.load()
	if err != nil {
		return err
	}
	if state.ProbeResults == nil {
		state.ProbeResults = map[string]ProbeRecord{}
	}
	state.ProbeResults[probeKey(record.SiteID, record.AccountID)] = record
	return s.save(state)
}

func (s *SQLiteStore) GetLatestProbeResult(_ context.Context, siteID string, accountID int64) (ProbeRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return ProbeRecord{}, false, err
	}
	record, ok := state.ProbeResults[probeKey(siteID, accountID)]
	return record, ok, nil
}

func (s *SQLiteStore) SaveProbeRun(_ context.Context, run ProbeRunRecord) (ProbeRunRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if run.SiteID == "" {
		return ProbeRunRecord{}, fmt.Errorf("site ID is required")
	}
	if run.AccountID <= 0 {
		return ProbeRunRecord{}, fmt.Errorf("account ID is required")
	}
	state, err := s.load()
	if err != nil {
		return ProbeRunRecord{}, err
	}
	if state.ProbeRuns == nil {
		state.ProbeRuns = map[string]ProbeRunRecord{}
	}
	if run.ID == "" {
		run.ID = fmt.Sprintf("probe_run_%d", state.NextID)
		state.NextID++
	}
	applyProbeRunDefaults(&run)
	state.ProbeRuns[run.ID] = run
	if err := s.save(state); err != nil {
		return ProbeRunRecord{}, err
	}
	return run, nil
}

func (s *SQLiteStore) GetLatestProbeRun(_ context.Context, siteID string, accountID int64) (ProbeRunRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return ProbeRunRecord{}, false, err
	}
	runs := probeRunsForAccount(state.ProbeRuns, siteID, accountID)
	if len(runs) == 0 {
		return ProbeRunRecord{}, false, nil
	}
	return runs[0], true, nil
}

func (s *SQLiteStore) ListProbeRuns(_ context.Context, siteID string, accountID int64, limit int) ([]ProbeRunRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return nil, err
	}
	runs := probeRunsForAccount(state.ProbeRuns, siteID, accountID)
	if limit > 0 && len(runs) > limit {
		runs = runs[:limit]
	}
	return runs, nil
}

func (s *SQLiteStore) SaveAccountControlState(_ context.Context, record AccountControlStateRecord) (AccountControlStateRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if record.SiteID == "" {
		return AccountControlStateRecord{}, fmt.Errorf("site ID is required")
	}
	if record.AccountID <= 0 {
		return AccountControlStateRecord{}, fmt.Errorf("account ID is required")
	}
	state, err := s.load()
	if err != nil {
		return AccountControlStateRecord{}, err
	}
	if state.AccountControls == nil {
		state.AccountControls = map[string]AccountControlStateRecord{}
	}
	key := accountControlKey(record.SiteID, record.AccountID)
	if existing, ok := state.AccountControls[key]; ok {
		if record.ID == "" {
			record.ID = existing.ID
		}
		if record.CreatedAt.IsZero() {
			record.CreatedAt = existing.CreatedAt
		}
	}
	if record.ID == "" {
		record.ID = fmt.Sprintf("account_control_%d", state.NextID)
		state.NextID++
	}
	applyAccountControlStateDefaults(&record)
	state.AccountControls[key] = record
	if err := s.save(state); err != nil {
		return AccountControlStateRecord{}, err
	}
	return record, nil
}

func (s *SQLiteStore) GetAccountControlState(_ context.Context, siteID string, accountID int64) (AccountControlStateRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return AccountControlStateRecord{}, false, err
	}
	record, ok := state.AccountControls[accountControlKey(siteID, accountID)]
	return record, ok, nil
}

func (s *SQLiteStore) ListAccountControlStates(_ context.Context, siteID string) ([]AccountControlStateRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return nil, err
	}
	out := make([]AccountControlStateRecord, 0, len(state.AccountControls))
	for _, record := range state.AccountControls {
		if siteID == "" || record.SiteID == siteID {
			out = append(out, record)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].SiteID != out[j].SiteID {
			return out[i].SiteID < out[j].SiteID
		}
		return out[i].AccountID < out[j].AccountID
	})
	return out, nil
}

func (s *SQLiteStore) SaveDecisionPlan(_ context.Context, plan DecisionPlanRecord) (DecisionPlanRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if plan.SiteID == "" {
		return DecisionPlanRecord{}, fmt.Errorf("site ID is required")
	}
	state, err := s.load()
	if err != nil {
		return DecisionPlanRecord{}, err
	}
	if state.DecisionPlans == nil {
		state.DecisionPlans = map[string]DecisionPlanRecord{}
	}
	if plan.ID == "" {
		plan.ID = fmt.Sprintf("plan_%d", state.NextID)
		state.NextID++
	}
	if plan.CreatedAt.IsZero() {
		plan.CreatedAt = time.Now()
	}
	state.DecisionPlans[plan.ID] = plan
	if err := s.save(state); err != nil {
		return DecisionPlanRecord{}, err
	}
	return plan, nil
}

func (s *SQLiteStore) GetDecisionPlan(_ context.Context, planID string) (DecisionPlanRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return DecisionPlanRecord{}, false, err
	}
	plan, ok := state.DecisionPlans[planID]
	return plan, ok, nil
}

func (s *SQLiteStore) SaveEvent(_ context.Context, event EventRecord) (SaveEventResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if event.SiteID == "" {
		return SaveEventResult{}, fmt.Errorf("site ID is required")
	}
	if event.EventType == "" {
		return SaveEventResult{}, fmt.Errorf("event type is required")
	}
	state, err := s.load()
	if err != nil {
		return SaveEventResult{}, err
	}
	if event.ID == "" {
		event.ID = fmt.Sprintf("event_%d", state.NextID)
		state.NextID++
	}
	if event.CreatedAt.IsZero() {
		event.CreatedAt = time.Now()
	}
	if existing, suppressed := suppressDuplicateEvent(&state, event); suppressed {
		if err := s.save(state); err != nil {
			return SaveEventResult{}, err
		}
		return SaveEventResult{Event: existing, Created: false}, nil
	}
	state.Events = append(state.Events, event)
	if err := s.save(state); err != nil {
		return SaveEventResult{}, err
	}
	return SaveEventResult{Event: event, Created: true}, nil
}

func (s *SQLiteStore) ListEvents(_ context.Context, siteID string, limit int) ([]EventRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if limit <= 0 {
		limit = 50
	}
	state, err := s.load()
	if err != nil {
		return nil, err
	}
	out := make([]EventRecord, 0, len(state.Events))
	for i := len(state.Events) - 1; i >= 0 && len(out) < limit; i-- {
		event := state.Events[i]
		if siteID == "" || event.SiteID == siteID {
			out = append(out, event)
		}
	}
	return out, nil
}

func (s *SQLiteStore) GetEvent(_ context.Context, eventID string) (EventRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if eventID == "" {
		return EventRecord{}, false, fmt.Errorf("event ID is required")
	}
	state, err := s.load()
	if err != nil {
		return EventRecord{}, false, err
	}
	for _, event := range state.Events {
		if event.ID == eventID {
			return event, true, nil
		}
	}
	return EventRecord{}, false, nil
}

func (s *SQLiteStore) SaveAlertChannel(_ context.Context, channel AlertChannelRecord) (AlertChannelRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if channel.SiteID == "" {
		return AlertChannelRecord{}, fmt.Errorf("site ID is required")
	}
	if channel.Name == "" {
		return AlertChannelRecord{}, fmt.Errorf("alert channel name is required")
	}
	if channel.Type == "" {
		return AlertChannelRecord{}, fmt.Errorf("alert channel type is required")
	}
	state, err := s.load()
	if err != nil {
		return AlertChannelRecord{}, err
	}
	if state.AlertChannels == nil {
		state.AlertChannels = map[string]AlertChannelRecord{}
	}
	if channel.ID == "" {
		channel.ID = fmt.Sprintf("alert_channel_%d", state.NextID)
		state.NextID++
	}
	if channel.Status == "" {
		channel.Status = "active"
	}
	now := time.Now()
	if channel.CreatedAt.IsZero() {
		channel.CreatedAt = now
	}
	channel.UpdatedAt = now
	state.AlertChannels[channel.ID] = channel
	if err := s.save(state); err != nil {
		return AlertChannelRecord{}, err
	}
	return channel, nil
}

func (s *SQLiteStore) ListAlertChannels(_ context.Context, siteID string) ([]AlertChannelRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return nil, err
	}
	out := make([]AlertChannelRecord, 0, len(state.AlertChannels))
	for _, channel := range state.AlertChannels {
		if siteID == "" || channel.SiteID == siteID {
			out = append(out, channel)
		}
	}
	return out, nil
}

func (s *SQLiteStore) SaveAlertDelivery(_ context.Context, delivery AlertDeliveryRecord) (AlertDeliveryRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if delivery.SiteID == "" {
		return AlertDeliveryRecord{}, fmt.Errorf("site ID is required")
	}
	if delivery.EventID == "" {
		return AlertDeliveryRecord{}, fmt.Errorf("event ID is required")
	}
	if delivery.ChannelID == "" {
		return AlertDeliveryRecord{}, fmt.Errorf("channel ID is required")
	}
	state, err := s.load()
	if err != nil {
		return AlertDeliveryRecord{}, err
	}
	if delivery.ID == "" {
		delivery.ID = fmt.Sprintf("alert_delivery_%d", state.NextID)
		state.NextID++
	}
	if delivery.CreatedAt.IsZero() {
		delivery.CreatedAt = time.Now()
	}
	state.AlertDeliveries = append(state.AlertDeliveries, delivery)
	if err := s.save(state); err != nil {
		return AlertDeliveryRecord{}, err
	}
	return delivery, nil
}

func (s *SQLiteStore) ListAlertDeliveries(_ context.Context, siteID string, limit int) ([]AlertDeliveryRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if limit <= 0 {
		limit = 50
	}
	state, err := s.load()
	if err != nil {
		return nil, err
	}
	out := make([]AlertDeliveryRecord, 0, len(state.AlertDeliveries))
	for i := len(state.AlertDeliveries) - 1; i >= 0 && len(out) < limit; i-- {
		delivery := state.AlertDeliveries[i]
		if siteID == "" || delivery.SiteID == siteID {
			out = append(out, delivery)
		}
	}
	return out, nil
}

func (s *SQLiteStore) SaveActuatorRun(_ context.Context, run ActuatorRunRecord) (ActuatorRunRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if run.SiteID == "" {
		return ActuatorRunRecord{}, fmt.Errorf("site ID is required")
	}
	state, err := s.load()
	if err != nil {
		return ActuatorRunRecord{}, err
	}
	if state.ActuatorRuns == nil {
		state.ActuatorRuns = map[string]ActuatorRunRecord{}
	}
	if state.ActuatorKeys == nil {
		state.ActuatorKeys = map[string]string{}
	}
	if run.ID == "" {
		run.ID = fmt.Sprintf("run_%d", state.NextID)
		state.NextID++
	}
	if run.CreatedAt.IsZero() {
		run.CreatedAt = time.Now()
	}
	state.ActuatorRuns[run.ID] = run
	if run.IdempotencyKey != "" {
		state.ActuatorKeys[actuatorKey(run.SiteID, run.IdempotencyKey)] = run.ID
	}
	if err := s.save(state); err != nil {
		return ActuatorRunRecord{}, err
	}
	return run, nil
}

func (s *SQLiteStore) GetActuatorRunByKey(_ context.Context, siteID string, key string) (ActuatorRunRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return ActuatorRunRecord{}, false, err
	}
	runID, ok := state.ActuatorKeys[actuatorKey(siteID, key)]
	if !ok {
		return ActuatorRunRecord{}, false, nil
	}
	run, ok := state.ActuatorRuns[runID]
	return run, ok, nil
}

func (s *SQLiteStore) GetActuatorRun(_ context.Context, runID string) (ActuatorRunRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return ActuatorRunRecord{}, false, err
	}
	run, ok := state.ActuatorRuns[runID]
	return run, ok, nil
}

func (s *SQLiteStore) ListActuatorRuns(_ context.Context, siteID string, limit int) ([]ActuatorRunRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if limit <= 0 {
		limit = 50
	}
	state, err := s.load()
	if err != nil {
		return nil, err
	}
	out := make([]ActuatorRunRecord, 0, len(state.ActuatorRuns))
	for _, run := range state.ActuatorRuns {
		if siteID == "" || run.SiteID == siteID {
			out = append(out, run)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *SQLiteStore) SaveRestoreSchedule(_ context.Context, schedule RestoreScheduleRecord) (RestoreScheduleRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if schedule.SiteID == "" {
		return RestoreScheduleRecord{}, fmt.Errorf("site ID is required")
	}
	if schedule.AccountID <= 0 {
		return RestoreScheduleRecord{}, fmt.Errorf("account ID is required")
	}
	if schedule.RestoreAt.IsZero() {
		return RestoreScheduleRecord{}, fmt.Errorf("restore_at is required")
	}
	state, err := s.load()
	if err != nil {
		return RestoreScheduleRecord{}, err
	}
	if state.RestoreSchedules == nil {
		state.RestoreSchedules = map[string]RestoreScheduleRecord{}
	}
	if schedule.ID == "" {
		schedule.ID = fmt.Sprintf("restore_%d", state.NextID)
		state.NextID++
	}
	if schedule.Status == "" {
		schedule.Status = RestoreStatusPending
	}
	now := time.Now()
	if schedule.CreatedAt.IsZero() {
		schedule.CreatedAt = now
	}
	schedule.UpdatedAt = now
	state.RestoreSchedules[schedule.ID] = schedule
	if err := s.save(state); err != nil {
		return RestoreScheduleRecord{}, err
	}
	return schedule, nil
}

func (s *SQLiteStore) ListDueRestoreSchedules(_ context.Context, siteID string, now time.Time, limit int) ([]RestoreScheduleRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if now.IsZero() {
		now = time.Now()
	}
	if limit <= 0 {
		limit = 50
	}
	state, err := s.load()
	if err != nil {
		return nil, err
	}
	out := make([]RestoreScheduleRecord, 0, limit)
	for _, schedule := range state.RestoreSchedules {
		if len(out) >= limit {
			break
		}
		if siteID != "" && schedule.SiteID != siteID {
			continue
		}
		if schedule.Status != RestoreStatusPending {
			continue
		}
		if schedule.RestoreAt.After(now) {
			continue
		}
		out = append(out, schedule)
	}
	return out, nil
}

func (s *SQLiteStore) MarkRestoreScheduleStatus(_ context.Context, scheduleID string, status string, message string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if scheduleID == "" {
		return fmt.Errorf("schedule ID is required")
	}
	state, err := s.load()
	if err != nil {
		return err
	}
	schedule, ok := state.RestoreSchedules[scheduleID]
	if !ok {
		return fmt.Errorf("restore schedule not found")
	}
	schedule.Status = status
	schedule.Message = message
	schedule.UpdatedAt = time.Now()
	state.RestoreSchedules[scheduleID] = schedule
	return s.save(state)
}

func (s *SQLiteStore) SaveUpstreamKey(_ context.Context, key UpstreamKeyRecord) (UpstreamKeyRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if key.SiteID == "" {
		return UpstreamKeyRecord{}, fmt.Errorf("site ID is required")
	}
	if key.Name == "" {
		return UpstreamKeyRecord{}, fmt.Errorf("key name is required")
	}
	state, err := s.load()
	if err != nil {
		return UpstreamKeyRecord{}, err
	}
	if state.UpstreamKeys == nil {
		state.UpstreamKeys = map[string]UpstreamKeyRecord{}
	}
	if key.ID == "" {
		key.ID = fmt.Sprintf("ukey_%d", state.NextID)
		state.NextID++
	}
	if key.Status == "" {
		key.Status = "active"
	}
	if key.Source == "" {
		key.Source = "manual"
	}
	key.CostCNYPerUSD = calculateKeyCost(key.RechargeRatioCNYPerUSDT, key.GroupRateMultiplier)
	now := time.Now()
	if key.CreatedAt.IsZero() {
		key.CreatedAt = now
	}
	key.UpdatedAt = now
	state.UpstreamKeys[key.ID] = key
	if err := s.save(state); err != nil {
		return UpstreamKeyRecord{}, err
	}
	return key, nil
}

func (s *SQLiteStore) ListUpstreamKeys(_ context.Context, siteID string) ([]UpstreamKeyRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return nil, err
	}
	out := make([]UpstreamKeyRecord, 0, len(state.UpstreamKeys))
	for _, key := range state.UpstreamKeys {
		if siteID == "" || key.SiteID == siteID {
			out = append(out, key)
		}
	}
	return out, nil
}

func (s *SQLiteStore) GetUpstreamKey(_ context.Context, keyID string) (UpstreamKeyRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return UpstreamKeyRecord{}, false, err
	}
	key, ok := state.UpstreamKeys[keyID]
	return key, ok, nil
}

func (s *SQLiteStore) SaveUpstreamKeyAccountLink(_ context.Context, link UpstreamKeyAccountLinkRecord) (UpstreamKeyAccountLinkRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if link.SiteID == "" {
		return UpstreamKeyAccountLinkRecord{}, fmt.Errorf("site ID is required")
	}
	if link.UpstreamKeyID == "" {
		return UpstreamKeyAccountLinkRecord{}, fmt.Errorf("upstream key ID is required")
	}
	if link.AccountID <= 0 {
		return UpstreamKeyAccountLinkRecord{}, fmt.Errorf("account ID is required")
	}
	state, err := s.load()
	if err != nil {
		return UpstreamKeyAccountLinkRecord{}, err
	}
	if state.UpstreamKeyLinks == nil {
		state.UpstreamKeyLinks = map[string]UpstreamKeyAccountLinkRecord{}
	}
	for _, existing := range state.UpstreamKeyLinks {
		if existing.SiteID == link.SiteID && existing.UpstreamKeyID == link.UpstreamKeyID && existing.AccountID == link.AccountID {
			if link.AccountName != "" {
				existing.AccountName = link.AccountName
			}
			if link.Status != "" {
				existing.Status = link.Status
			}
			if !link.LastSyncedAt.IsZero() {
				existing.LastSyncedAt = link.LastSyncedAt
			}
			existing.UpdatedAt = time.Now()
			state.UpstreamKeyLinks[existing.ID] = existing
			if err := s.save(state); err != nil {
				return UpstreamKeyAccountLinkRecord{}, err
			}
			return existing, nil
		}
	}
	if link.ID == "" {
		link.ID = fmt.Sprintf("ukey_link_%d", state.NextID)
		state.NextID++
	}
	if link.Status == "" {
		link.Status = "linked"
	}
	now := time.Now()
	if link.CreatedAt.IsZero() {
		link.CreatedAt = now
	}
	link.UpdatedAt = now
	state.UpstreamKeyLinks[link.ID] = link
	if err := s.save(state); err != nil {
		return UpstreamKeyAccountLinkRecord{}, err
	}
	return link, nil
}

func (s *SQLiteStore) ListUpstreamKeyAccountLinks(_ context.Context, siteID string, upstreamKeyID string) ([]UpstreamKeyAccountLinkRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return nil, err
	}
	out := make([]UpstreamKeyAccountLinkRecord, 0, len(state.UpstreamKeyLinks))
	for _, link := range state.UpstreamKeyLinks {
		if siteID != "" && link.SiteID != siteID {
			continue
		}
		if upstreamKeyID != "" && link.UpstreamKeyID != upstreamKeyID {
			continue
		}
		out = append(out, link)
	}
	return out, nil
}

func (s *SQLiteStore) SaveCostSnapshot(_ context.Context, snapshot CostSnapshotRecord) (CostSnapshotRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if snapshot.SiteID == "" {
		return CostSnapshotRecord{}, fmt.Errorf("site ID is required")
	}
	if snapshot.UpstreamKeyID == "" {
		return CostSnapshotRecord{}, fmt.Errorf("upstream key ID is required")
	}
	state, err := s.load()
	if err != nil {
		return CostSnapshotRecord{}, err
	}
	if snapshot.ID == "" {
		snapshot.ID = fmt.Sprintf("cost_%d", state.NextID)
		state.NextID++
	}
	if snapshot.CreatedAt.IsZero() {
		snapshot.CreatedAt = time.Now()
	}
	state.CostSnapshots = append(state.CostSnapshots, snapshot)
	if err := s.save(state); err != nil {
		return CostSnapshotRecord{}, err
	}
	return snapshot, nil
}

func (s *SQLiteStore) ListCostSnapshots(_ context.Context, upstreamKeyID string) ([]CostSnapshotRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return nil, err
	}
	out := make([]CostSnapshotRecord, 0, len(state.CostSnapshots))
	for i := len(state.CostSnapshots) - 1; i >= 0; i-- {
		snapshot := state.CostSnapshots[i]
		if upstreamKeyID == "" || snapshot.UpstreamKeyID == upstreamKeyID {
			out = append(out, snapshot)
		}
	}
	return out, nil
}

func (s *SQLiteStore) SaveBalanceSample(_ context.Context, sample BalanceSampleRecord) (BalanceSampleRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if sample.SiteID == "" {
		return BalanceSampleRecord{}, fmt.Errorf("site ID is required")
	}
	state, err := s.load()
	if err != nil {
		return BalanceSampleRecord{}, err
	}
	if sample.ID == "" {
		sample.ID = fmt.Sprintf("balance_%d", state.NextID)
		state.NextID++
	}
	if sample.Source == "" {
		sample.Source = "manual"
	}
	eta := estimateBalanceETA(sample.AvailableCredit, burnRates{
		oneHour:        sample.BurnRate1H,
		sixHourAvg:     sample.BurnRate6H,
		twentyFourHour: sample.BurnRate24H,
	})
	sample.BurnRatePerHour = eta.BurnRatePerHour
	sample.ETAHours = eta.ETAHours
	sample.Level = eta.Level
	if sample.CreatedAt.IsZero() {
		sample.CreatedAt = time.Now()
	}
	state.BalanceSamples = append(state.BalanceSamples, sample)
	if err := s.save(state); err != nil {
		return BalanceSampleRecord{}, err
	}
	return sample, nil
}

func (s *SQLiteStore) GetLatestBalanceSample(_ context.Context, siteID string) (BalanceSampleRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return BalanceSampleRecord{}, false, err
	}
	for i := len(state.BalanceSamples) - 1; i >= 0; i-- {
		sample := state.BalanceSamples[i]
		if siteID == "" || sample.SiteID == siteID {
			return sample, true, nil
		}
	}
	return BalanceSampleRecord{}, false, nil
}

func (s *SQLiteStore) SaveMonitoringPolicy(_ context.Context, policy MonitoringPolicyRecord) (MonitoringPolicyRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if policy.SiteID == "" {
		return MonitoringPolicyRecord{}, fmt.Errorf("site ID is required")
	}
	if policy.Name == "" {
		return MonitoringPolicyRecord{}, fmt.Errorf("policy name is required")
	}
	if policy.Scope == "" {
		return MonitoringPolicyRecord{}, fmt.Errorf("policy scope is required")
	}
	state, err := s.load()
	if err != nil {
		return MonitoringPolicyRecord{}, err
	}
	if state.Policies == nil {
		state.Policies = map[string]MonitoringPolicyRecord{}
	}
	if policy.ID == "" {
		policy.ID = fmt.Sprintf("policy_%d", state.NextID)
		state.NextID++
	}
	applyMonitoringPolicyDefaults(&policy)
	now := time.Now()
	if policy.CreatedAt.IsZero() {
		policy.CreatedAt = now
	}
	policy.UpdatedAt = now
	state.Policies[policy.ID] = policy
	if err := s.save(state); err != nil {
		return MonitoringPolicyRecord{}, err
	}
	return policy, nil
}

func (s *SQLiteStore) ListMonitoringPolicies(_ context.Context, siteID string) ([]MonitoringPolicyRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return nil, err
	}
	out := make([]MonitoringPolicyRecord, 0, len(state.Policies))
	for _, policy := range state.Policies {
		if siteID == "" || policy.SiteID == siteID {
			out = append(out, policy)
		}
	}
	return out, nil
}
