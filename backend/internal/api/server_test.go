package api

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/actuator"
	"github.com/FatBallFish/account_pool_console/backend/internal/control"
	"github.com/FatBallFish/account_pool_console/backend/internal/decision"
	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/health"
	"github.com/FatBallFish/account_pool_console/backend/internal/probe"
	"github.com/FatBallFish/account_pool_console/backend/internal/secret"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
	"github.com/FatBallFish/account_pool_console/backend/internal/upstream"
)

func TestServerListSitesIncludesEmptyDataArray(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})

	req := httptest.NewRequest(http.MethodGet, "/api/sites", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s, want 200", rec.Code, rec.Body.String())
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	rawData, ok := payload["data"]
	if !ok {
		t.Fatalf("response body = %s, want data: [] present for empty list", rec.Body.String())
	}
	var data []siteResponse
	if err := json.Unmarshal(rawData, &data); err != nil {
		t.Fatalf("decode data: %v raw=%s", err, string(rawData))
	}
	if len(data) != 0 {
		t.Fatalf("data length = %d, want 0", len(data))
	}
}

func TestServerDeletesSite(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})

	createBody := []byte(`{"name":"Local","base_url":"http://sub2api.local","admin_token":"secret","role":"local"}`)
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader(createBody))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)

	deleteReq := httptest.NewRequest(http.MethodDelete, "/api/sites/"+createResp.Data.ID, nil)
	deleteRec := httptest.NewRecorder()
	server.ServeHTTP(deleteRec, deleteReq)
	if deleteRec.Code != http.StatusOK {
		t.Fatalf("delete status = %d, body=%s", deleteRec.Code, deleteRec.Body.String())
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/sites", nil)
	listRec := httptest.NewRecorder()
	server.ServeHTTP(listRec, listReq)
	var listResp responseEnvelope[[]siteResponse]
	decodeResponse(t, listRec, &listResp)
	if len(listResp.Data) != 0 {
		t.Fatalf("sites after delete = %+v, want empty", listResp.Data)
	}
}

func TestServerLocalSiteLifecycleRedactsAdminToken(t *testing.T) {
	t.Parallel()

	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "pool.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})

	body := []byte(`{"name":"Local","base_url":"http://sub2api.local","admin_token":"secret"}`)
	req := httptest.NewRequest(http.MethodPut, "/api/local-site", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("save local site status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var saveResp responseEnvelope[localSiteResponse]
	decodeResponse(t, rec, &saveResp)
	if saveResp.Data.AdminToken != "" || !saveResp.Data.AdminTokenConfigured {
		t.Fatalf("local site token leaked or not configured: %+v", saveResp.Data)
	}

	getReq := httptest.NewRequest(http.MethodGet, "/api/local-site", nil)
	getRec := httptest.NewRecorder()
	server.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("get local site status = %d, body=%s", getRec.Code, getRec.Body.String())
	}
	var getResp responseEnvelope[localSiteResponse]
	decodeResponse(t, getRec, &getResp)
	if getResp.Data.BaseURL != "http://sub2api.local" || getResp.Data.AdminToken != "" {
		t.Fatalf("unexpected local site response: %+v", getResp.Data)
	}
}

func TestServerLocalSiteUpdatePreservesExistingTokenWhenBlank(t *testing.T) {
	t.Parallel()

	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "pool.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})

	createReq := httptest.NewRequest(http.MethodPut, "/api/local-site", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local","admin_token":"secret"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusOK {
		t.Fatalf("create local site status = %d, body=%s", createRec.Code, createRec.Body.String())
	}

	updateReq := httptest.NewRequest(http.MethodPut, "/api/local-site", bytes.NewReader([]byte(`{"name":"Renamed","base_url":"http://sub2api.renamed","admin_token":""}`)))
	updateRec := httptest.NewRecorder()
	server.ServeHTTP(updateRec, updateReq)
	if updateRec.Code != http.StatusOK {
		t.Fatalf("update local site status = %d, body=%s", updateRec.Code, updateRec.Body.String())
	}
	var updateResp responseEnvelope[localSiteResponse]
	decodeResponse(t, updateRec, &updateResp)
	if updateResp.Data.AdminToken != "" || !updateResp.Data.AdminTokenConfigured {
		t.Fatalf("local site token leaked or lost after blank update: %+v", updateResp.Data)
	}

	site, ok, err := store.GetLocalSite(context.Background())
	if err != nil {
		t.Fatalf("GetLocalSite returned error: %v", err)
	}
	if !ok {
		t.Fatal("local site missing after update")
	}
	if site.Name != "Renamed" || site.BaseURL != "http://sub2api.renamed" || site.AdminToken != "secret" {
		t.Fatalf("unexpected persisted local site after blank-token update: %+v", site)
	}
}

func TestServerLocalSiteCompatibilityInventoryAndHealthRoutes(t *testing.T) {
	t.Parallel()

	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "pool.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})

	createReq := httptest.NewRequest(http.MethodPut, "/api/local-site", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local","admin_token":"secret"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusOK {
		t.Fatalf("create local site status = %d, body=%s", createRec.Code, createRec.Body.String())
	}

	inventoryReq := httptest.NewRequest(http.MethodGet, "/api/sites/local/inventory", nil)
	inventoryRec := httptest.NewRecorder()
	server.ServeHTTP(inventoryRec, inventoryReq)
	if inventoryRec.Code != http.StatusNotFound {
		t.Fatalf("inventory status = %d, body=%s, want 404", inventoryRec.Code, inventoryRec.Body.String())
	}

	healthReq := httptest.NewRequest(http.MethodGet, "/api/sites/local/health", nil)
	healthRec := httptest.NewRecorder()
	server.ServeHTTP(healthRec, healthReq)
	if healthRec.Code != http.StatusNotFound {
		t.Fatalf("health status = %d, body=%s, want 404", healthRec.Code, healthRec.Body.String())
	}

	for _, path := range []string{"/api/local-site/inventory", "/api/local-site/health"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, body=%s, want 200 compatibility response", path, rec.Code, rec.Body.String())
		}
	}

	syncReq := httptest.NewRequest(http.MethodPost, "/api/local-site/sync", nil)
	syncRec := httptest.NewRecorder()
	server.ServeHTTP(syncRec, syncReq)
	if syncRec.Code != http.StatusBadRequest {
		t.Fatalf("local sync status = %d, body=%s, want 400", syncRec.Code, syncRec.Body.String())
	}
}

func TestServerSchedulerSettingsLifecycle(t *testing.T) {
	t.Parallel()

	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "pool.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})

	getReq := httptest.NewRequest(http.MethodGet, "/api/settings/scheduler", nil)
	getRec := httptest.NewRecorder()
	server.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("get scheduler settings status = %d, body=%s", getRec.Code, getRec.Body.String())
	}
	var getResp responseEnvelope[storage.SchedulerSettings]
	decodeResponse(t, getRec, &getResp)
	if getResp.Data.LocalCollectionIntervalSeconds != 60 || getResp.Data.UpstreamScanIntervalSeconds != 60 {
		t.Fatalf("unexpected default scheduler settings: %+v", getResp.Data)
	}

	updateBody := []byte(`{
		"local_collection_interval_seconds": 30,
		"upstream_scan_interval_seconds": 180,
		"idle_probe_after_seconds": 2400,
		"probe_cooldown_seconds": 900,
		"probe_concurrency": 2,
		"passive_window_seconds": 600
	}`)
	updateReq := httptest.NewRequest(http.MethodPut, "/api/settings/scheduler", bytes.NewReader(updateBody))
	updateRec := httptest.NewRecorder()
	server.ServeHTTP(updateRec, updateReq)
	if updateRec.Code != http.StatusOK {
		t.Fatalf("update scheduler settings status = %d, body=%s", updateRec.Code, updateRec.Body.String())
	}
	var updateResp responseEnvelope[storage.SchedulerSettings]
	decodeResponse(t, updateRec, &updateResp)
	if updateResp.Data.LocalCollectionIntervalSeconds != 30 ||
		updateResp.Data.UpstreamScanIntervalSeconds != 180 ||
		updateResp.Data.PassiveWindowSeconds != 600 {
		t.Fatalf("unexpected updated scheduler settings: %+v", updateResp.Data)
	}
}

func TestServerSchedulerSettingsNormalizesEmptyValues(t *testing.T) {
	t.Parallel()

	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "pool.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})

	req := httptest.NewRequest(http.MethodPut, "/api/settings/scheduler", bytes.NewReader([]byte(`{}`)))
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("update scheduler settings status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var resp responseEnvelope[storage.SchedulerSettings]
	decodeResponse(t, rec, &resp)
	if resp.Data.LocalCollectionIntervalSeconds != 60 ||
		resp.Data.UpstreamScanIntervalSeconds != 60 ||
		resp.Data.ProbeConcurrency != 4 {
		t.Fatalf("empty scheduler settings were not normalized: %+v", resp.Data)
	}
}

func TestServerAccountControlsListDefaultsToUnmanaged(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	inventory := domain.Inventory{
		Accounts: []domain.AccountMirror{{
			RemoteID:       101,
			Name:           "openai-a",
			Platform:       "openai",
			GroupIDs:       []int64{10},
			Priority:       20,
			RateMultiplier: 1.2,
		}},
		Groups: []domain.GroupMirror{{RemoteID: 10, Name: "vip", Platform: "openai"}},
	}
	if err := store.SaveInventory(context.Background(), "local", inventory); err != nil {
		t.Fatalf("SaveInventory returned error: %v", err)
	}
	server := NewServer(Config{Store: store})

	req := httptest.NewRequest(http.MethodGet, "/api/sites/local/account-controls", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var resp responseEnvelope[[]accountControlResponse]
	decodeResponse(t, rec, &resp)
	if len(resp.Data) != 1 {
		t.Fatalf("account controls length = %d, want 1", len(resp.Data))
	}
	got := resp.Data[0]
	if got.AccountID != 101 || got.AccountName != "openai-a" || got.ControlState != "unmanaged" || got.Managed || got.MonitorEnabled {
		t.Fatalf("unexpected account control response: %+v", got)
	}
	if len(got.GroupNames) != 1 || got.GroupNames[0] != "vip" || got.Priority != 20 || got.RateMultiplier != 1.2 {
		t.Fatalf("unexpected account metadata: %+v", got)
	}
}

func TestServerAccountControlUpdateEnablesManagedAndRecordsEvent(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	if err := store.SaveInventory(context.Background(), "local", domain.Inventory{
		Accounts: []domain.AccountMirror{{RemoteID: 101, Name: "openai-a", Platform: "openai"}},
	}); err != nil {
		t.Fatalf("SaveInventory returned error: %v", err)
	}
	server := NewServer(Config{Store: store})

	req := httptest.NewRequest(http.MethodPut, "/api/sites/local/account-controls/101", bytes.NewReader([]byte(`{"monitor_enabled":true,"managed":true,"policy_id":"policy_low"}`)))
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var resp responseEnvelope[accountControlResponse]
	decodeResponse(t, rec, &resp)
	if !resp.Data.MonitorEnabled || !resp.Data.Managed || resp.Data.ControlState != "managed_healthy" || resp.Data.PolicyID != "policy_low" {
		t.Fatalf("unexpected updated account control: %+v", resp.Data)
	}
	events, err := store.ListEvents(context.Background(), "local", 20)
	if err != nil {
		t.Fatalf("ListEvents returned error: %v", err)
	}
	types := map[string]bool{}
	for _, event := range events {
		types[event.EventType] = true
	}
	if !types["account_monitoring_enabled"] || !types["account_management_enabled"] {
		t.Fatalf("events = %+v, want monitoring and management enabled events", events)
	}
}

func TestServerAccountControlUpdateCanSetObserveOnly(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})

	req := httptest.NewRequest(http.MethodPut, "/api/sites/local/account-controls/101", bytes.NewReader([]byte(`{"monitor_enabled":true,"managed":false}`)))
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var resp responseEnvelope[accountControlResponse]
	decodeResponse(t, rec, &resp)
	if !resp.Data.MonitorEnabled || resp.Data.Managed || resp.Data.ControlState != "observing" {
		t.Fatalf("unexpected observe-only account control: %+v", resp.Data)
	}
}

func TestServerAccountControlUpdateRejectsInvalidAccountID(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})

	req := httptest.NewRequest(http.MethodPut, "/api/sites/local/account-controls/not-a-number", bytes.NewReader([]byte(`{"monitor_enabled":true}`)))
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body=%s, want 400", rec.Code, rec.Body.String())
	}
}

func TestServerControlDashboardSummarizesAccountStates(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	if err := store.SaveInventory(context.Background(), "local", domain.Inventory{
		Accounts: []domain.AccountMirror{
			{RemoteID: 101, Name: "healthy", Platform: "openai"},
			{RemoteID: 102, Name: "suspect", Platform: "openai"},
			{RemoteID: 103, Name: "disabled", Platform: "openai"},
			{RemoteID: 104, Name: "recovering", Platform: "openai"},
			{RemoteID: 105, Name: "unmanaged", Platform: "openai"},
		},
	}); err != nil {
		t.Fatalf("SaveInventory returned error: %v", err)
	}
	for _, state := range []storage.AccountControlStateRecord{
		{SiteID: "local", AccountID: 101, MonitorEnabled: true, Managed: true, ControlState: control.ControlStateManagedHealthy},
		{SiteID: "local", AccountID: 102, MonitorEnabled: true, Managed: true, ControlState: control.ControlStateSuspect},
		{SiteID: "local", AccountID: 103, MonitorEnabled: true, Managed: false, ControlState: control.ControlStateTemporarilyDisabled},
		{SiteID: "local", AccountID: 104, MonitorEnabled: true, Managed: false, ControlState: control.ControlStateRecovering},
	} {
		if _, err := store.SaveAccountControlState(context.Background(), state); err != nil {
			t.Fatalf("SaveAccountControlState returned error: %v", err)
		}
	}
	if _, err := store.SaveEvent(context.Background(), storage.EventRecord{SiteID: "local", AccountID: 102, EventType: "account_probe_round_failed", Level: "warning", Title: "failed"}); err != nil {
		t.Fatalf("SaveEvent returned error: %v", err)
	}
	server := NewServer(Config{Store: store})

	req := httptest.NewRequest(http.MethodGet, "/api/sites/local/control-dashboard", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var resp responseEnvelope[controlDashboardResponse]
	decodeResponse(t, rec, &resp)
	if resp.Data.TotalAccounts != 5 ||
		resp.Data.MonitorEnabledAccounts != 4 ||
		resp.Data.ManagedAccounts != 2 ||
		resp.Data.HealthyAccounts != 1 ||
		resp.Data.DegradedAccounts != 1 ||
		resp.Data.TempUnschedulableAccounts != 0 ||
		resp.Data.DisabledByPoolAccounts != 1 ||
		resp.Data.RecoveringAccounts != 1 ||
		resp.Data.UnmanagedAccounts != 1 {
		t.Fatalf("unexpected dashboard metrics: %+v", resp.Data)
	}
	if len(resp.Data.RecentEvents) != 1 || len(resp.Data.ProblemAccounts) != 3 {
		t.Fatalf("recent events/problem accounts = %+v/%+v", resp.Data.RecentEvents, resp.Data.ProblemAccounts)
	}
}

func TestServerStreamEmitsSnapshotTick(t *testing.T) {
	t.Parallel()

	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "pool.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})

	req := httptest.NewRequest(http.MethodGet, "/api/stream?once=1", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("stream status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/event-stream") {
		t.Fatalf("Content-Type = %q, want text/event-stream", got)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "event: snapshot_tick") || !strings.Contains(body, "data:") {
		t.Fatalf("unexpected stream body: %q", body)
	}
}

func TestServerLocalSiteInitialCollectionCreatesOverview(t *testing.T) {
	t.Parallel()

	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "pool.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
	}
	server := NewServer(Config{
		Store: store,
		SourceFactory: func(domain.Site) InventorySource {
			return staticSource{snapshot: domain.AssetSnapshot{
				Accounts: []domain.AccountAsset{{
					RemoteID:    10,
					Name:        "grouped",
					Platform:    "openai",
					Type:        "api_key",
					Status:      "active",
					Schedulable: true,
					GroupIDs:    []int64{1},
				}},
				Groups: []domain.GroupAsset{{RemoteID: 1, Name: "OpenAI Fast", Platform: "openai", Status: "active"}},
			}}
		},
		SignalSourceFactory: func(domain.Site) PassiveSignalSource {
			return staticSignalSource{signals: map[int64]health.Signals{
				10: {SuccessCount: 9, ErrorCount: 1},
			}}
		},
	})

	req := httptest.NewRequest(http.MethodPut, "/api/local-site", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local","admin_token":"secret"}`)))
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("save local site status = %d, body=%s", rec.Code, rec.Body.String())
	}

	overviewResp := waitForLocalOverview(t, server, func(record storage.OverviewSnapshotRecord) bool {
		return record.AccountCount == 1
	})
	if overviewResp.Data.SiteID != "local" || overviewResp.Data.AccountCount != 1 || overviewResp.Data.ErrorRate != 0.1 {
		t.Fatalf("unexpected overview after local site save: %+v", overviewResp.Data)
	}
}

func waitForLocalOverview(t *testing.T, server *Server, ready func(storage.OverviewSnapshotRecord) bool) responseEnvelope[storage.OverviewSnapshotRecord] {
	t.Helper()
	var overviewResp responseEnvelope[storage.OverviewSnapshotRecord]
	deadline := time.Now().Add(2 * time.Second)
	for {
		overviewReq := httptest.NewRequest(http.MethodGet, "/api/local-site/overview", nil)
		overviewRec := httptest.NewRecorder()
		server.ServeHTTP(overviewRec, overviewReq)
		if overviewRec.Code != http.StatusOK {
			t.Fatalf("overview status = %d, body=%s", overviewRec.Code, overviewRec.Body.String())
		}
		decodeResponse(t, overviewRec, &overviewResp)
		if ready(overviewResp.Data) {
			return overviewResp
		}
		if time.Now().After(deadline) {
			return overviewResp
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestServerLocalSnapshotAPIsReturnEmptyBeforeCollection(t *testing.T) {
	t.Parallel()

	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "pool.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
	}
	local, err := domain.NewLocalSite(domain.LocalSiteInput{Name: "Local", BaseURL: "http://sub2api.local", AdminToken: "secret"})
	if err != nil {
		t.Fatalf("NewLocalSite returned error: %v", err)
	}
	if _, err := store.SaveLocalSite(context.Background(), local); err != nil {
		t.Fatalf("SaveLocalSite returned error: %v", err)
	}
	server := NewServer(Config{
		Store: store,
		SourceFactory: func(domain.Site) InventorySource {
			t.Fatal("snapshot API should not call remote inventory source")
			return nil
		},
	})

	overviewReq := httptest.NewRequest(http.MethodGet, "/api/local-site/overview", nil)
	overviewRec := httptest.NewRecorder()
	server.ServeHTTP(overviewRec, overviewReq)
	if overviewRec.Code != http.StatusOK {
		t.Fatalf("overview status = %d, body=%s", overviewRec.Code, overviewRec.Body.String())
	}
	var overviewResp responseEnvelope[storage.OverviewSnapshotRecord]
	decodeResponse(t, overviewRec, &overviewResp)
	if overviewResp.Data.SiteID != "local" || overviewResp.Data.AccountCount != 0 {
		t.Fatalf("unexpected empty overview: %+v", overviewResp.Data)
	}

	accountsReq := httptest.NewRequest(http.MethodGet, "/api/local-site/accounts", nil)
	accountsRec := httptest.NewRecorder()
	server.ServeHTTP(accountsRec, accountsReq)
	if accountsRec.Code != http.StatusOK {
		t.Fatalf("accounts status = %d, body=%s", accountsRec.Code, accountsRec.Body.String())
	}
	var accountsResp responseEnvelope[storage.AccountHealthSnapshotRecord]
	decodeResponse(t, accountsRec, &accountsResp)
	if accountsResp.Data.SiteID != "local" || len(accountsResp.Data.Accounts) != 0 {
		t.Fatalf("unexpected empty accounts: %+v", accountsResp.Data)
	}

	groupsReq := httptest.NewRequest(http.MethodGet, "/api/local-site/groups", nil)
	groupsRec := httptest.NewRecorder()
	server.ServeHTTP(groupsRec, groupsReq)
	if groupsRec.Code != http.StatusOK {
		t.Fatalf("groups status = %d, body=%s", groupsRec.Code, groupsRec.Body.String())
	}
	var groupsResp responseEnvelope[storage.GroupHealthSnapshotRecord]
	decodeResponse(t, groupsRec, &groupsResp)
	if groupsResp.Data.SiteID != "local" || len(groupsResp.Data.Groups) != 0 {
		t.Fatalf("unexpected empty groups: %+v", groupsResp.Data)
	}
}

func TestServerLocalSiteTestConnectionAcceptsUnsavedConfig(t *testing.T) {
	t.Parallel()

	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "pool.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
	}
	server := NewServer(Config{
		Store: store,
		SourceFactory: func(site domain.Site) InventorySource {
			if site.BaseURL != "http://sub2api.local" || site.AdminToken != "draft-token" {
				t.Fatalf("source site = %+v, want request body config", site)
			}
			return staticSource{snapshot: domain.AssetSnapshot{
				Accounts: []domain.AccountAsset{{RemoteID: 10, Name: "openai-01", Platform: "openai", Status: "active", Schedulable: true}},
				Groups:   []domain.GroupAsset{{RemoteID: 1, Name: "OpenAI", Platform: "openai", Status: "active"}},
			}}
		},
	})

	body := []byte(`{"name":"Draft","base_url":"http://sub2api.local","admin_token":"draft-token"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/local-site/test-connection", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("test local site status = %d, body=%s, want 200", rec.Code, rec.Body.String())
	}
	var resp responseEnvelope[siteConnectionTestResponse]
	decodeResponse(t, rec, &resp)
	if !resp.Data.Success || resp.Data.AccountCount != 1 || resp.Data.GroupCount != 1 {
		t.Fatalf("unexpected test response: %+v", resp.Data)
	}
	if _, ok, err := store.GetLocalSite(context.Background()); err != nil || ok {
		t.Fatalf("local site saved during test: ok=%v err=%v", ok, err)
	}
}

func TestServerUpstreamSiteCRUDRedactsCredentials(t *testing.T) {
	t.Parallel()

	upstreamServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/auth/login" {
			http.NotFound(w, r)
			return
		}
		writeSub2APIEnvelope(t, w, map[string]any{
			"access_token":  "access-token",
			"refresh_token": "refresh-token",
			"expires_in":    3600,
		})
	}))
	defer upstreamServer.Close()

	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "pool.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
	}
	server := NewServer(Config{
		Store:              store,
		UpstreamUserClient: upstream.NewUserClient(upstream.UserClientConfig{HTTPClient: upstreamServer.Client()}),
	})

	body := []byte(`{"name":"Vendor","base_url":"` + upstreamServer.URL + `","username":"user@example.com","password":"password","recharge_ratio_cny_per_usd":7.2,"sync_interval_seconds":120}`)
	req := httptest.NewRequest(http.MethodPost, "/api/upstream-sites", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create upstream status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var createResp responseEnvelope[upstreamSiteResponse]
	decodeResponse(t, rec, &createResp)
	if createResp.Data.ID == "" || createResp.Data.Password != "" || !createResp.Data.PasswordConfigured {
		t.Fatalf("unexpected create upstream response: %+v", createResp.Data)
	}
	if createResp.Data.SyncIntervalSeconds != 120 {
		t.Fatalf("sync interval = %d, want 120", createResp.Data.SyncIntervalSeconds)
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/upstream-sites", nil)
	listRec := httptest.NewRecorder()
	server.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list upstream status = %d, body=%s", listRec.Code, listRec.Body.String())
	}
	var listResp responseEnvelope[[]upstreamSiteResponse]
	decodeResponse(t, listRec, &listResp)
	if len(listResp.Data) != 1 || listResp.Data[0].Password != "" {
		t.Fatalf("unexpected upstream list: %+v", listResp.Data)
	}
}

func TestServerUpstreamSiteTestLoginAcceptsUnsavedConfig(t *testing.T) {
	t.Parallel()

	upstreamServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/auth/login" {
			http.NotFound(w, r)
			return
		}
		writeSub2APIEnvelope(t, w, map[string]any{
			"access_token": "access-token",
			"expires_in":   3600,
		})
	}))
	defer upstreamServer.Close()

	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "pool.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
	}
	server := NewServer(Config{
		Store:              store,
		UpstreamUserClient: upstream.NewUserClient(upstream.UserClientConfig{HTTPClient: upstreamServer.Client()}),
	})

	body := []byte(`{"name":"Vendor","base_url":"` + upstreamServer.URL + `","username":"user@example.com","password":"password","recharge_ratio_cny_per_usd":7.2}`)
	req := httptest.NewRequest(http.MethodPost, "/api/upstream-sites/test-login", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("test login status = %d, body=%s, want 200", rec.Code, rec.Body.String())
	}
	var resp responseEnvelope[map[string]any]
	decodeResponse(t, rec, &resp)
	if resp.Data["success"] != true || resp.Data["token_configured"] != true {
		t.Fatalf("unexpected test login response: %+v", resp.Data)
	}
	sites, err := store.ListUpstreamSites(context.Background())
	if err != nil {
		t.Fatalf("ListUpstreamSites returned error: %v", err)
	}
	if len(sites) != 0 {
		t.Fatalf("upstream sites = %+v, want no saved site for test login", sites)
	}
}

func TestServerCreateUpstreamSiteRequiresValidLogin(t *testing.T) {
	t.Parallel()

	upstreamServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/auth/login" {
			http.NotFound(w, r)
			return
		}
		http.Error(w, `{"code":401,"message":"invalid password"}`, http.StatusUnauthorized)
	}))
	defer upstreamServer.Close()

	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "pool.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
	}
	server := NewServer(Config{
		Store:              store,
		UpstreamUserClient: upstream.NewUserClient(upstream.UserClientConfig{HTTPClient: upstreamServer.Client()}),
	})

	body := []byte(`{"name":"Vendor","base_url":"` + upstreamServer.URL + `","username":"user@example.com","password":"bad-password","recharge_ratio_cny_per_usd":7.2}`)
	req := httptest.NewRequest(http.MethodPost, "/api/upstream-sites", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("create upstream status = %d, body=%s, want 502", rec.Code, rec.Body.String())
	}
	sites, err := store.ListUpstreamSites(context.Background())
	if err != nil {
		t.Fatalf("ListUpstreamSites returned error: %v", err)
	}
	if len(sites) != 0 {
		t.Fatalf("upstream sites = %+v, want no saved site after login failure", sites)
	}
}

func TestServerUpstreamBalanceMissingReturnsNullData(t *testing.T) {
	t.Parallel()

	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "pool.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})

	req := httptest.NewRequest(http.MethodGet, "/api/upstream-sites/upstream_404/balance", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("missing balance status = %d, body=%s, want 200", rec.Code, rec.Body.String())
	}
	var raw struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&raw); err != nil {
		t.Fatalf("decode missing balance response: %v", err)
	}
	if raw.Code != 0 || strings.TrimSpace(string(raw.Data)) != "null" {
		t.Fatalf("missing balance response = %s, want code 0 data null", rec.Body.String())
	}
}

func TestServerLocalBalanceMissingReturnsNullData(t *testing.T) {
	t.Parallel()

	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "pool.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore returned error: %v", err)
	}
	site, err := domain.NewLocalSite(domain.LocalSiteInput{
		Name:       "Local",
		BaseURL:    "http://sub2api.local",
		AdminToken: "secret",
	})
	if err != nil {
		t.Fatalf("NewLocalSite returned error: %v", err)
	}
	if _, err := store.SaveLocalSite(context.Background(), site); err != nil {
		t.Fatalf("SaveLocalSite returned error: %v", err)
	}
	server := NewServer(Config{Store: store})

	req := httptest.NewRequest(http.MethodGet, "/api/sites/local/balance", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("missing local balance status = %d, body=%s, want 200", rec.Code, rec.Body.String())
	}
	var raw struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&raw); err != nil {
		t.Fatalf("decode missing local balance response: %v", err)
	}
	if raw.Code != 0 || strings.TrimSpace(string(raw.Data)) != "null" {
		t.Fatalf("missing local balance response = %s, want code 0 data null", rec.Body.String())
	}
}

func TestServerSiteLifecycleAndManualSync(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{
		Store: store,
		SourceFactory: func(site domain.Site) InventorySource {
			if site.BaseURL != "http://sub2api.local" {
				t.Fatalf("unexpected site base URL for source: %s", site.BaseURL)
			}
			return staticSource{snapshot: domain.AssetSnapshot{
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
			}}
		},
		SignalSourceFactory: func(site domain.Site) PassiveSignalSource {
			return staticSignalSource{
				signals: map[int64]health.Signals{
					10: {
						SuccessCount: 12,
						ErrorCount:   0,
						P95LatencyMS: 900,
						P95TTFTMS:    200,
					},
				},
			}
		},
	})

	createBody := []byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader(createBody))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)
	if createResp.Data.ID == "" || createResp.Data.AdminToken != "" || !createResp.Data.AdminTokenConfigured {
		t.Fatalf("unexpected create site response: %+v", createResp.Data)
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/sites", nil)
	listRec := httptest.NewRecorder()
	server.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list status = %d, body=%s", listRec.Code, listRec.Body.String())
	}
	var listResp responseEnvelope[[]siteResponse]
	decodeResponse(t, listRec, &listResp)
	if len(listResp.Data) != 1 || listResp.Data[0].BaseURL != "http://sub2api.local" {
		t.Fatalf("unexpected list response: %+v", listResp.Data)
	}
	if !listResp.Data[0].AdminTokenConfigured || listResp.Data[0].AdminToken != "" {
		t.Fatalf("list response token metadata = %+v, want configured flag without token", listResp.Data[0])
	}

	syncReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/sync", nil)
	syncRec := httptest.NewRecorder()
	server.ServeHTTP(syncRec, syncReq)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("sync status = %d, body=%s", syncRec.Code, syncRec.Body.String())
	}

	inventoryReq := httptest.NewRequest(http.MethodGet, "/api/sites/"+createResp.Data.ID+"/inventory", nil)
	inventoryRec := httptest.NewRecorder()
	server.ServeHTTP(inventoryRec, inventoryReq)
	if inventoryRec.Code != http.StatusOK {
		t.Fatalf("inventory status = %d, body=%s", inventoryRec.Code, inventoryRec.Body.String())
	}
	var inventoryResp responseEnvelope[inventoryResponse]
	decodeResponse(t, inventoryRec, &inventoryResp)
	if inventoryResp.Data.Inventory.Platforms["openai"].AccountCount != 1 {
		t.Fatalf("unexpected inventory response: %+v", inventoryResp.Data.Inventory)
	}

	healthReq := httptest.NewRequest(http.MethodGet, "/api/sites/"+createResp.Data.ID+"/health", nil)
	healthRec := httptest.NewRecorder()
	server.ServeHTTP(healthRec, healthReq)
	if healthRec.Code != http.StatusOK {
		t.Fatalf("health status = %d, body=%s", healthRec.Code, healthRec.Body.String())
	}
	var healthResp responseEnvelope[healthResponse]
	decodeResponse(t, healthRec, &healthResp)
	if len(healthResp.Data.Accounts) != 1 {
		t.Fatalf("health accounts length = %d, want 1", len(healthResp.Data.Accounts))
	}
	if healthResp.Data.Accounts[0].Source != "dispatch_strategy" {
		t.Fatalf("health source = %q, want dispatch_strategy", healthResp.Data.Accounts[0].Source)
	}
	if healthResp.Data.Accounts[0].Score != 70 {
		t.Fatalf("health score = %f, want unmanaged dispatch score 70", healthResp.Data.Accounts[0].Score)
	}
	checkedAt := time.Date(2026, 6, 26, 12, 0, 0, 0, time.UTC)
	if _, err := store.SaveProbeRun(context.Background(), storage.ProbeRunRecord{
		SiteID:               createResp.Data.ID,
		AccountID:            10,
		Status:               control.ProbeRunStatusPassed,
		SuccessCount:         1,
		RequiredSuccessCount: 1,
		StartedAt:            checkedAt,
		FinishedAt:           checkedAt,
		Results: []storage.ProbeRunResultRecord{{
			Model:      "gpt-4.1-mini",
			Status:     "success",
			StatusCode: http.StatusOK,
			Message:    "pong",
			LatencyMS:  123,
		}},
	}); err != nil {
		t.Fatalf("SaveProbeRun returned error: %v", err)
	}
	healthRec = httptest.NewRecorder()
	server.ServeHTTP(healthRec, healthReq)
	if healthRec.Code != http.StatusOK {
		t.Fatalf("health status after probe = %d, body=%s", healthRec.Code, healthRec.Body.String())
	}
	decodeResponse(t, healthRec, &healthResp)
	if healthResp.Data.Accounts[0].LastProbe == nil {
		t.Fatal("LastProbe is nil, want latest probe result in health response")
	}
	if healthResp.Data.Accounts[0].LastProbe.Model != "gpt-4.1-mini" || healthResp.Data.Accounts[0].LastProbe.Status != probe.StatusOperational {
		t.Fatalf("unexpected last probe: %+v", healthResp.Data.Accounts[0].LastProbe)
	}
	if healthResp.Data.Platforms["openai"].AccountCount != 1 {
		t.Fatalf("health platform summary = %+v", healthResp.Data.Platforms)
	}

	keyBody := []byte(`{"name":"OpenAI cheap key","platform":"openai","group_id":1,"group_name":"OpenAI Fast","group_rate_multiplier":0.18,"recharge_ratio_cny_per_usdt":7.2,"key_prefix":"sk-test","source":"manual"}`)
	keyReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/upstream-keys", bytes.NewReader(keyBody))
	keyRec := httptest.NewRecorder()
	server.ServeHTTP(keyRec, keyReq)
	if keyRec.Code != http.StatusCreated {
		t.Fatalf("create upstream key status = %d, body=%s", keyRec.Code, keyRec.Body.String())
	}
	var keyResp responseEnvelope[upstreamKeyResponse]
	decodeResponse(t, keyRec, &keyResp)
	if keyResp.Data.ID == "" || keyResp.Data.CostCNYPerUSD != 1.296 {
		t.Fatalf("unexpected upstream key response: %+v", keyResp.Data)
	}
	listKeysReq := httptest.NewRequest(http.MethodGet, "/api/sites/"+createResp.Data.ID+"/upstream-keys", nil)
	listKeysRec := httptest.NewRecorder()
	server.ServeHTTP(listKeysRec, listKeysReq)
	if listKeysRec.Code != http.StatusOK {
		t.Fatalf("list upstream keys status = %d, body=%s", listKeysRec.Code, listKeysRec.Body.String())
	}
	var listKeysResp responseEnvelope[[]upstreamKeyResponse]
	decodeResponse(t, listKeysRec, &listKeysResp)
	if len(listKeysResp.Data) != 1 || listKeysResp.Data[0].ID != keyResp.Data.ID {
		t.Fatalf("unexpected upstream key list: %+v", listKeysResp.Data)
	}

	balanceBody := []byte(`{"available_credit":100,"source":"manual","burn_rate_1h":10,"burn_rate_6h":6,"burn_rate_24h":2}`)
	balanceReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/balance-samples", bytes.NewReader(balanceBody))
	balanceRec := httptest.NewRecorder()
	server.ServeHTTP(balanceRec, balanceReq)
	if balanceRec.Code != http.StatusCreated {
		t.Fatalf("create balance sample status = %d, body=%s", balanceRec.Code, balanceRec.Body.String())
	}
	var balanceResp responseEnvelope[balanceSampleResponse]
	decodeResponse(t, balanceRec, &balanceResp)
	if balanceResp.Data.Level != "warning" || balanceResp.Data.ETAHours <= 13 {
		t.Fatalf("unexpected balance sample response: %+v", balanceResp.Data)
	}
	latestBalanceReq := httptest.NewRequest(http.MethodGet, "/api/sites/"+createResp.Data.ID+"/balance", nil)
	latestBalanceRec := httptest.NewRecorder()
	server.ServeHTTP(latestBalanceRec, latestBalanceReq)
	if latestBalanceRec.Code != http.StatusOK {
		t.Fatalf("latest balance status = %d, body=%s", latestBalanceRec.Code, latestBalanceRec.Body.String())
	}
	var latestBalanceResp responseEnvelope[balanceSampleResponse]
	decodeResponse(t, latestBalanceRec, &latestBalanceResp)
	if latestBalanceResp.Data.ID != balanceResp.Data.ID {
		t.Fatalf("latest balance = %+v, want saved sample", latestBalanceResp.Data)
	}
}

func TestServerHealthFallsBackWhenPassiveSignalsAreSlow(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{
		Store:               store,
		HealthSignalTimeout: 20 * time.Millisecond,
		SourceFactory: func(domain.Site) InventorySource {
			return staticSource{snapshot: domain.AssetSnapshot{
				Accounts: []domain.AccountAsset{{
					RemoteID:    10,
					Name:        "openai-01",
					Platform:    "openai",
					Status:      "active",
					Schedulable: true,
					Priority:    20,
				}},
			}}
		},
		SignalSourceFactory: func(domain.Site) PassiveSignalSource {
			return slowSignalSource{delay: time.Second}
		},
	})

	createBody := []byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader(createBody))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)

	syncReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/sync", nil)
	syncRec := httptest.NewRecorder()
	server.ServeHTTP(syncRec, syncReq)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("sync status = %d, body=%s", syncRec.Code, syncRec.Body.String())
	}

	started := time.Now()
	healthReq := httptest.NewRequest(http.MethodGet, "/api/sites/"+createResp.Data.ID+"/health", nil)
	healthRec := httptest.NewRecorder()
	server.ServeHTTP(healthRec, healthReq)
	elapsed := time.Since(started)
	if healthRec.Code != http.StatusOK {
		t.Fatalf("health status = %d, body=%s", healthRec.Code, healthRec.Body.String())
	}
	if elapsed > 250*time.Millisecond {
		t.Fatalf("health took %s, want timeout fallback under 250ms", elapsed)
	}
	var healthResp responseEnvelope[healthResponse]
	decodeResponse(t, healthRec, &healthResp)
	if len(healthResp.Data.Accounts) != 1 {
		t.Fatalf("health accounts length = %d, want 1", len(healthResp.Data.Accounts))
	}
	if healthResp.Data.Accounts[0].Source == "passive_traffic" {
		t.Fatalf("health source = %q, want fallback without slow passive signal", healthResp.Data.Accounts[0].Source)
	}
}

func TestServerCreateUpstreamKeyEncryptsPlaintext(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	sealer, err := secret.NewAESGCMSealerFromString("0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatalf("NewAESGCMSealerFromString returned error: %v", err)
	}
	server := NewServer(Config{Store: store, SecretSealer: sealer})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)

	body := []byte(`{"name":"OpenAI key","platform":"openai","group_id":1,"group_name":"OpenAI Fast","group_rate_multiplier":0.18,"recharge_ratio_cny_per_usdt":7.2,"key_plaintext":"sk-abcdefghijklmnopqrstuvwxyz","source":"manual"}`)
	keyReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/upstream-keys", bytes.NewReader(body))
	keyRec := httptest.NewRecorder()
	server.ServeHTTP(keyRec, keyReq)
	if keyRec.Code != http.StatusCreated {
		t.Fatalf("create upstream key status = %d, body=%s", keyRec.Code, keyRec.Body.String())
	}
	if strings.Contains(keyRec.Body.String(), "sk-abcdefghijklmnopqrstuvwxyz") {
		t.Fatalf("response leaked plaintext: %s", keyRec.Body.String())
	}
	var keyResp responseEnvelope[upstreamKeyResponse]
	decodeResponse(t, keyRec, &keyResp)
	if keyResp.Data.KeyPrefix != "sk-a" || keyResp.Data.KeySuffix != "wxyz" {
		t.Fatalf("key prefix/suffix = %q/%q", keyResp.Data.KeyPrefix, keyResp.Data.KeySuffix)
	}
	if keyResp.Data.KeyPlaintextEncrypted == "" || strings.Contains(keyResp.Data.KeyPlaintextEncrypted, "sk-abcdefghijklmnopqrstuvwxyz") {
		t.Fatalf("encrypted key = %q, want encrypted value without plaintext", keyResp.Data.KeyPlaintextEncrypted)
	}
	opened, err := sealer.Open(keyResp.Data.KeyPlaintextEncrypted)
	if err != nil {
		t.Fatalf("Open encrypted key returned error: %v", err)
	}
	if opened != "sk-abcdefghijklmnopqrstuvwxyz" {
		t.Fatalf("opened key = %q, want original plaintext", opened)
	}
}

func TestServerRunMonitorCycleSyncsAndAppliesDryRun(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	target := &recordingTarget{updates: map[int64][]int{}}
	server := NewServer(Config{
		Store: store,
		SourceFactory: func(domain.Site) InventorySource {
			return staticSource{snapshot: domain.AssetSnapshot{
				Accounts: []domain.AccountAsset{{
					RemoteID:    10,
					Name:        "openai-unstable",
					Platform:    "openai",
					Status:      "active",
					Schedulable: true,
					Priority:    10,
					GroupIDs:    []int64{1},
				}},
				Groups: []domain.GroupAsset{{
					RemoteID:       1,
					Name:           "OpenAI",
					Platform:       "openai",
					RateMultiplier: 1,
					Status:         "active",
				}},
			}}
		},
		SignalSourceFactory: func(domain.Site) PassiveSignalSource {
			return staticSignalSource{
				signals: map[int64]health.Signals{
					10: {SuccessCount: 0, ErrorCount: 20},
				},
			}
		},
		ActuatorTargetFactory: func(domain.Site) actuator.Target {
			return target
		},
	})

	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)

	runReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/monitor/run", bytes.NewReader([]byte(`{"sync_inventory":true,"apply_mode":"dry_run"}`)))
	runRec := httptest.NewRecorder()
	server.ServeHTTP(runRec, runReq)
	if runRec.Code != http.StatusOK {
		t.Fatalf("monitor run status = %d, body=%s", runRec.Code, runRec.Body.String())
	}
	var runResp responseEnvelope[monitorRunResponse]
	decodeResponse(t, runRec, &runResp)
	if runResp.Data.PlanID == "" || runResp.Data.ActionCount == 0 || runResp.Data.ActuatorRunID == "" {
		t.Fatalf("unexpected monitor run response: %+v", runResp.Data)
	}
	if len(target.updates) != 0 {
		t.Fatalf("target updates = %+v, want no priority update for dry-run monitor cycle", target.updates)
	}
}

func TestServerTestsSiteConnectionWithoutSavingInventory(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	sourceCalls := 0
	server := NewServer(Config{
		Store: store,
		SourceFactory: func(domain.Site) InventorySource {
			sourceCalls++
			return staticSource{snapshot: domain.AssetSnapshot{
				Accounts: []domain.AccountAsset{{RemoteID: 10, Name: "openai-01", Platform: "openai", Status: "active", Schedulable: true}},
				Groups:   []domain.GroupAsset{{RemoteID: 1, Name: "OpenAI", Platform: "openai", Status: "active"}},
			}}
		},
	})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)

	testReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/test-connection", nil)
	testRec := httptest.NewRecorder()
	server.ServeHTTP(testRec, testReq)
	if testRec.Code != http.StatusOK {
		t.Fatalf("test connection status = %d, body=%s", testRec.Code, testRec.Body.String())
	}
	var testResp responseEnvelope[siteConnectionTestResponse]
	decodeResponse(t, testRec, &testResp)
	if !testResp.Data.Success || testResp.Data.AccountCount != 1 || testResp.Data.GroupCount != 1 || testResp.Data.Message != "连接成功" {
		t.Fatalf("unexpected connection response: %+v", testResp.Data)
	}
	if testResp.Data.AdminTokenConfigured != true {
		t.Fatalf("admin token configured = %v, want true without exposing token", testResp.Data.AdminTokenConfigured)
	}
	if sourceCalls != 1 {
		t.Fatalf("source calls = %d, want 1", sourceCalls)
	}
	if _, ok, err := store.GetLatestInventory(context.Background(), createResp.Data.ID); err != nil || ok {
		t.Fatalf("inventory saved during connection test: ok=%v err=%v", ok, err)
	}
}

func TestServerRevealUpstreamKeyDecryptsAndAudits(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	sealer, err := secret.NewAESGCMSealerFromString("0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatalf("NewAESGCMSealerFromString returned error: %v", err)
	}
	server := NewServer(Config{Store: store, SecretSealer: sealer})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)
	body := []byte(`{"name":"OpenAI key","platform":"openai","group_id":1,"group_name":"OpenAI Fast","group_rate_multiplier":0.18,"recharge_ratio_cny_per_usdt":7.2,"key_plaintext":"sk-abcdefghijklmnopqrstuvwxyz","source":"manual"}`)
	keyReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/upstream-keys", bytes.NewReader(body))
	keyRec := httptest.NewRecorder()
	server.ServeHTTP(keyRec, keyReq)
	if keyRec.Code != http.StatusCreated {
		t.Fatalf("create upstream key status = %d, body=%s", keyRec.Code, keyRec.Body.String())
	}
	var keyResp responseEnvelope[upstreamKeyResponse]
	decodeResponse(t, keyRec, &keyResp)

	revealReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/upstream-keys/"+keyResp.Data.ID+"/reveal", nil)
	revealRec := httptest.NewRecorder()
	server.ServeHTTP(revealRec, revealReq)
	if revealRec.Code != http.StatusOK {
		t.Fatalf("reveal status = %d, body=%s", revealRec.Code, revealRec.Body.String())
	}
	var revealResp responseEnvelope[upstreamKeyRevealResponse]
	decodeResponse(t, revealRec, &revealResp)
	if revealResp.Data.KeyPlaintext != "sk-abcdefghijklmnopqrstuvwxyz" || revealResp.Data.KeyID != keyResp.Data.ID {
		t.Fatalf("unexpected reveal response: %+v", revealResp.Data)
	}
	events, err := store.ListEvents(context.Background(), createResp.Data.ID, 20)
	if err != nil {
		t.Fatalf("ListEvents returned error: %v", err)
	}
	foundRevealEvent := false
	for _, event := range events {
		if event.EventType == "upstream_key_revealed" && event.Payload["key_id"] == keyResp.Data.ID {
			foundRevealEvent = true
			break
		}
	}
	if !foundRevealEvent {
		t.Fatalf("events = %+v, want upstream_key_revealed audit event", events)
	}
}

func TestServerLinksUpstreamKeyToAccountsIdempotently(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)
	keyBody := []byte(`{"name":"OpenAI key","platform":"openai","group_id":1,"group_name":"OpenAI Fast","group_rate_multiplier":0.18,"recharge_ratio_cny_per_usdt":7.2,"key_prefix":"sk-test","source":"manual"}`)
	keyReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/upstream-keys", bytes.NewReader(keyBody))
	keyRec := httptest.NewRecorder()
	server.ServeHTTP(keyRec, keyReq)
	if keyRec.Code != http.StatusCreated {
		t.Fatalf("create upstream key status = %d, body=%s", keyRec.Code, keyRec.Body.String())
	}
	var keyResp responseEnvelope[upstreamKeyResponse]
	decodeResponse(t, keyRec, &keyResp)

	linkBody := []byte(`{"accounts":[{"account_id":10,"account_name":"openai-01"},{"account_id":11,"account_name":"openai-02"}]}`)
	for i := 0; i < 2; i++ {
		linkReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/upstream-keys/"+keyResp.Data.ID+"/links", bytes.NewReader(linkBody))
		linkRec := httptest.NewRecorder()
		server.ServeHTTP(linkRec, linkReq)
		if linkRec.Code != http.StatusOK {
			t.Fatalf("link status = %d, body=%s", linkRec.Code, linkRec.Body.String())
		}
		var linkResp responseEnvelope[[]upstreamKeyAccountLinkResponse]
		decodeResponse(t, linkRec, &linkResp)
		if len(linkResp.Data) != 2 {
			t.Fatalf("link response length = %d, want 2: %+v", len(linkResp.Data), linkResp.Data)
		}
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/sites/"+createResp.Data.ID+"/upstream-keys/"+keyResp.Data.ID+"/links", nil)
	listRec := httptest.NewRecorder()
	server.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list links status = %d, body=%s", listRec.Code, listRec.Body.String())
	}
	var listResp responseEnvelope[[]upstreamKeyAccountLinkResponse]
	decodeResponse(t, listRec, &listResp)
	if len(listResp.Data) != 2 {
		t.Fatalf("list links length = %d, want idempotent 2 links: %+v", len(listResp.Data), listResp.Data)
	}
	events, err := store.ListEvents(context.Background(), createResp.Data.ID, 20)
	if err != nil {
		t.Fatalf("ListEvents returned error: %v", err)
	}
	foundLinkEvent := false
	for _, event := range events {
		if event.EventType == "upstream_key_linked" && event.Payload["key_id"] == keyResp.Data.ID {
			foundLinkEvent = true
			break
		}
	}
	if !foundLinkEvent {
		t.Fatalf("events = %+v, want upstream_key_linked audit event", events)
	}
}

func TestServerSyncsLinkedAccountsWithUpstreamKeyPlaintext(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	sealer, err := secret.NewAESGCMSealerFromString("0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatalf("NewAESGCMSealerFromString returned error: %v", err)
	}
	target := &recordingTarget{updates: map[int64][]int{}, credentials: map[int64]map[string]any{}}
	server := NewServer(Config{
		Store:        store,
		SecretSealer: sealer,
		ActuatorTargetFactory: func(domain.Site) actuator.Target {
			return target
		},
	})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)
	keyBody := []byte(`{"name":"OpenAI key","platform":"openai","group_id":1,"group_name":"OpenAI Fast","group_rate_multiplier":0.18,"recharge_ratio_cny_per_usdt":7.2,"key_plaintext":"sk-abcdefghijklmnopqrstuvwxyz","source":"manual"}`)
	keyReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/upstream-keys", bytes.NewReader(keyBody))
	keyRec := httptest.NewRecorder()
	server.ServeHTTP(keyRec, keyReq)
	if keyRec.Code != http.StatusCreated {
		t.Fatalf("create upstream key status = %d, body=%s", keyRec.Code, keyRec.Body.String())
	}
	var keyResp responseEnvelope[upstreamKeyResponse]
	decodeResponse(t, keyRec, &keyResp)
	linkBody := []byte(`{"accounts":[{"account_id":10,"account_name":"openai-01"},{"account_id":11,"account_name":"openai-02"}]}`)
	linkReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/upstream-keys/"+keyResp.Data.ID+"/links", bytes.NewReader(linkBody))
	linkRec := httptest.NewRecorder()
	server.ServeHTTP(linkRec, linkReq)
	if linkRec.Code != http.StatusOK {
		t.Fatalf("link status = %d, body=%s", linkRec.Code, linkRec.Body.String())
	}

	syncReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/upstream-keys/"+keyResp.Data.ID+"/sync-linked-accounts", nil)
	syncRec := httptest.NewRecorder()
	server.ServeHTTP(syncRec, syncReq)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("sync linked accounts status = %d, body=%s", syncRec.Code, syncRec.Body.String())
	}
	var syncResp responseEnvelope[upstreamKeySyncResponse]
	decodeResponse(t, syncRec, &syncResp)
	if syncResp.Data.SyncedCount != 2 || syncResp.Data.FailedCount != 0 {
		t.Fatalf("unexpected sync response: %+v", syncResp.Data)
	}
	for _, accountID := range []int64{10, 11} {
		if target.credentials[accountID]["api_key"] != "sk-abcdefghijklmnopqrstuvwxyz" {
			t.Fatalf("account %d credentials = %+v", accountID, target.credentials[accountID])
		}
	}
	links, err := store.ListUpstreamKeyAccountLinks(context.Background(), createResp.Data.ID, keyResp.Data.ID)
	if err != nil {
		t.Fatalf("ListUpstreamKeyAccountLinks returned error: %v", err)
	}
	for _, link := range links {
		if link.LastSyncedAt.IsZero() {
			t.Fatalf("link was not marked synced: %+v", link)
		}
	}
	events, err := store.ListEvents(context.Background(), createResp.Data.ID, 20)
	if err != nil {
		t.Fatalf("ListEvents returned error: %v", err)
	}
	foundSyncEvent := false
	for _, event := range events {
		if event.EventType == "upstream_key_synced" && event.Payload["key_id"] == keyResp.Data.ID {
			foundSyncEvent = true
			break
		}
	}
	if !foundSyncEvent {
		t.Fatalf("events = %+v, want upstream_key_synced audit event", events)
	}
}

func TestServerHealthIncludesAccountGroupHealth(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{
		Store: store,
		SourceFactory: func(domain.Site) InventorySource {
			return staticSource{snapshot: domain.AssetSnapshot{
				Accounts: []domain.AccountAsset{{
					RemoteID:    10,
					Name:        "openai-01",
					Platform:    "openai",
					Status:      "active",
					Schedulable: true,
					Priority:    20,
					GroupIDs:    []int64{1, 2},
				}},
				Groups: []domain.GroupAsset{
					{RemoteID: 1, Name: "OpenAI Fast", Platform: "openai", RateMultiplier: 0.18, Status: "active"},
					{RemoteID: 2, Name: "OpenAI Stable", Platform: "openai", RateMultiplier: 0.3, Status: "active"},
				},
			}}
		},
		SignalSourceFactory: func(domain.Site) PassiveSignalSource {
			return staticSignalSource{signals: map[int64]health.Signals{
				10: {SuccessCount: 12, ErrorCount: 3, P95LatencyMS: 900, P95TTFTMS: 200},
			}}
		},
	})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)
	syncReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/sync", nil)
	syncRec := httptest.NewRecorder()
	server.ServeHTTP(syncRec, syncReq)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("sync status = %d, body=%s", syncRec.Code, syncRec.Body.String())
	}

	healthReq := httptest.NewRequest(http.MethodGet, "/api/sites/"+createResp.Data.ID+"/health", nil)
	healthRec := httptest.NewRecorder()
	server.ServeHTTP(healthRec, healthReq)
	if healthRec.Code != http.StatusOK {
		t.Fatalf("health status = %d, body=%s", healthRec.Code, healthRec.Body.String())
	}
	var healthResp responseEnvelope[healthResponse]
	decodeResponse(t, healthRec, &healthResp)
	if len(healthResp.Data.AccountGroups) != 2 {
		t.Fatalf("account groups length = %d, want 2: %+v", len(healthResp.Data.AccountGroups), healthResp.Data.AccountGroups)
	}
	first := healthResp.Data.AccountGroups[0]
	if first.AccountID != 10 || first.GroupID != 1 || first.GroupName != "OpenAI Fast" {
		t.Fatalf("unexpected first account group: %+v", first)
	}
	if first.RecentSuccessCount != 0 || first.RecentErrorCount != 0 {
		t.Fatalf("unexpected first account group counts: %+v", first)
	}
	if first.Score <= 0 || first.HealthState == "" || first.CostCNYPerUSD != 0.18 {
		t.Fatalf("unexpected first account group health: %+v", first)
	}
}

func TestServerHealthIncludesScoreDeductions(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	site, err := domain.NewSite(domain.CreateSiteInput{
		Name:       "Local",
		BaseURL:    "http://sub2api.local",
		AdminToken: "secret",
		Role:       domain.SiteRoleLocal,
	})
	if err != nil {
		t.Fatalf("NewSite returned error: %v", err)
	}
	saved, err := store.CreateSite(context.Background(), site)
	if err != nil {
		t.Fatalf("CreateSite returned error: %v", err)
	}
	if err := store.SaveInventory(context.Background(), saved.ID, domain.Inventory{
		Accounts: []domain.AccountMirror{{
			RemoteID:    10,
			Name:        "openai-01",
			Platform:    "openai",
			Status:      "active",
			Schedulable: true,
		}},
		Platforms: map[string]domain.PlatformSummary{},
	}); err != nil {
		t.Fatalf("SaveInventory returned error: %v", err)
	}
	server := NewServer(Config{
		Store: store,
		SignalSourceFactory: func(domain.Site) PassiveSignalSource {
			return staticSignalSource{signals: map[int64]health.Signals{
				10: {SuccessCount: 5, ErrorCount: 5, P95LatencyMS: 12_000, P95TTFTMS: 14_000},
			}}
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/api/sites/"+saved.ID+"/health", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("health status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var resp responseEnvelope[healthResponse]
	decodeResponse(t, rec, &resp)
	if len(resp.Data.Accounts) != 1 {
		t.Fatalf("health accounts length = %d, want 1", len(resp.Data.Accounts))
	}
	if !accountHasDeduction(resp.Data.Accounts[0], "control_unmanaged") {
		t.Fatalf("health account deductions = %+v, want unmanaged dispatch deduction", resp.Data.Accounts[0].Deductions)
	}
}

func TestServerLocalAccountSnapshotReadsCachedData(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	local, err := domain.NewLocalSite(domain.LocalSiteInput{Name: "Local", BaseURL: "http://sub2api.local", AdminToken: "secret"})
	if err != nil {
		t.Fatalf("NewLocalSite returned error: %v", err)
	}
	if _, err := store.SaveLocalSite(ctx, local); err != nil {
		t.Fatalf("SaveLocalSite returned error: %v", err)
	}
	if err := store.SaveInventory(ctx, "local", domain.Inventory{
		Accounts: []domain.AccountMirror{{
			RemoteID:    10,
			Name:        "cached-account",
			Platform:    "openai",
			Status:      "active",
			Schedulable: true,
		}},
		Platforms: map[string]domain.PlatformSummary{},
	}); err != nil {
		t.Fatalf("SaveInventory returned error: %v", err)
	}
	if err := store.SaveAccountHealthSnapshot(ctx, storage.AccountHealthSnapshotRecord{
		SiteID:      "local",
		GeneratedAt: time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC),
		Accounts: []storage.AccountHealthSnapshot{{
			AccountID:   10,
			Name:        "cached-account",
			Platform:    "openai",
			Score:       88,
			HealthState: "degraded",
			Source:      "passive_traffic",
			Deductions: []health.ScoreDeduction{{
				Reason: "passive_error_rate",
				Points: 12,
			}},
		}},
	}); err != nil {
		t.Fatalf("SaveAccountHealthSnapshot returned error: %v", err)
	}
	signals := &recordingPassiveSignalSource{signals: map[int64]health.Signals{
		10: {SuccessCount: 100},
	}}
	server := NewServer(Config{
		Store: store,
		SignalSourceFactory: func(domain.Site) PassiveSignalSource {
			return signals
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/api/local-site/accounts", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("accounts status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if len(signals.queries) != 0 {
		t.Fatalf("local accounts queried passive signals %d times, want cached snapshot only", len(signals.queries))
	}
	var resp responseEnvelope[storage.AccountHealthSnapshotRecord]
	decodeResponse(t, rec, &resp)
	if len(resp.Data.Accounts) != 1 {
		t.Fatalf("account snapshot length = %d, want 1", len(resp.Data.Accounts))
	}
	got := resp.Data.Accounts[0]
	if got.Score != 88 || got.HealthState != "degraded" || got.Source != "passive_traffic" {
		t.Fatalf("account snapshot = %+v, want cached values", got)
	}
	if !snapshotHasDeduction(got, "passive_error_rate") {
		t.Fatalf("account deductions = %+v, want cached deductions", got.Deductions)
	}
}

func TestServerRequiresAdminPasswordWhenConfigured(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store, AdminPassword: "pool-secret"})

	for _, tc := range []struct {
		name   string
		header string
	}{
		{name: "missing admin password"},
		{name: "wrong admin password", header: "wrong-secret"},
		{name: "bearer token no longer accepted", header: "Bearer pool-secret"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/sites", nil)
			if tc.header != "" {
				req.Header.Set("X-Admin-Password", tc.header)
			}
			rec := httptest.NewRecorder()

			server.ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, body=%s, want 401", rec.Code, rec.Body.String())
			}
		})
	}

	req := httptest.NewRequest(http.MethodGet, "/api/sites", nil)
	req.Header.Set("X-Admin-Password", "pool-secret")
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("authorized status = %d, body=%s, want 200", rec.Code, rec.Body.String())
	}
}

func TestServerCORSAllowsConsoleOriginAndPreflightBeforeAuth(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store, AdminPassword: "pool-secret"})

	preflightReq := httptest.NewRequest(http.MethodOptions, "/api/sites", nil)
	preflightReq.Header.Set("Origin", "http://127.0.0.1:8091")
	preflightReq.Header.Set("Access-Control-Request-Method", http.MethodGet)
	preflightReq.Header.Set("Access-Control-Request-Headers", "x-admin-password,content-type")
	preflightRec := httptest.NewRecorder()
	server.ServeHTTP(preflightRec, preflightReq)

	if preflightRec.Code != http.StatusNoContent {
		t.Fatalf("preflight status = %d, body=%s, want 204 without auth", preflightRec.Code, preflightRec.Body.String())
	}
	if preflightRec.Header().Get("Access-Control-Allow-Origin") != "http://127.0.0.1:8091" {
		t.Fatalf("preflight allow origin = %q", preflightRec.Header().Get("Access-Control-Allow-Origin"))
	}
	if preflightRec.Header().Get("Access-Control-Allow-Headers") == "" {
		t.Fatalf("preflight allow headers is empty")
	}

	req := httptest.NewRequest(http.MethodGet, "/api/sites", nil)
	req.Header.Set("Origin", "http://127.0.0.1:8091")
	req.Header.Set("X-Admin-Password", "pool-secret")
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, body=%s, want 200", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "http://127.0.0.1:8091" {
		t.Fatalf("GET allow origin = %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestServerAllowsOpenAccessWhenAdminTokenIsNotConfigured(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})

	req := httptest.NewRequest(http.MethodGet, "/api/sites", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s, want open access when admin token is empty", rec.Code, rec.Body.String())
	}
}

func TestServerManualProbePersistsResult(t *testing.T) {
	t.Parallel()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("upstream path = %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"pong"}}]}`))
	}))
	t.Cleanup(upstream.Close)

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)

	body := []byte(`{"account_id":10,"platform":"openai_compatible","base_url":"` + upstream.URL + `","api_key":"sk-test","model":"gpt-4.1-mini"}`)
	probeReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/probe", bytes.NewReader(body))
	probeRec := httptest.NewRecorder()
	server.ServeHTTP(probeRec, probeReq)
	if probeRec.Code != http.StatusOK {
		t.Fatalf("probe status = %d, body=%s", probeRec.Code, probeRec.Body.String())
	}
	var probeResp responseEnvelope[probeResponse]
	decodeResponse(t, probeRec, &probeResp)
	if probeResp.Data.Status != probe.StatusOperational || probeResp.Data.Model != "gpt-4.1-mini" {
		t.Fatalf("unexpected probe response: %+v", probeResp.Data)
	}
	latest, ok, err := store.GetLatestProbeRun(context.Background(), createResp.Data.ID, 10)
	if err != nil || !ok || latest.Status != control.ProbeRunStatusPassed {
		t.Fatalf("latest probe run = %+v ok=%v err=%v", latest, ok, err)
	}
}

func TestServerAccountManualProbePersistsProbeRound(t *testing.T) {
	t.Parallel()

	requestedModels := []string{}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		requestedModels = append(requestedModels, payload.Model)
		w.Header().Set("Content-Type", "application/json")
		if payload.Model == "gpt-b" {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"message":"model unavailable"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"pong"}}]}`))
	}))
	t.Cleanup(upstream.Close)

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"`+upstream.URL+`","admin_token":"sk-test","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)
	if err := store.SaveInventory(context.Background(), createResp.Data.ID, domain.Inventory{
		Accounts: []domain.AccountMirror{{
			RemoteID:        101,
			Name:            "openai-a",
			Platform:        "openai",
			AvailableModels: []string{"gpt-a", "gpt-b", "gpt-c"},
		}},
	}); err != nil {
		t.Fatalf("SaveInventory returned error: %v", err)
	}
	if _, err := store.SaveMonitoringPolicy(context.Background(), storage.MonitoringPolicyRecord{
		SiteID:               createResp.Data.ID,
		Name:                 "Account probe policy",
		Scope:                "account",
		AccountID:            101,
		MinSuccessModelCount: 1,
		LatencyThresholdMS:   10000,
		Probe: storage.ProbePolicy{
			Models:            []string{"gpt-a", "gpt-b"},
			MaxModelsPerRound: 2,
			TimeoutMS:         15000,
		},
		RecoveryConditions: storage.RecoveryConditionsPolicy{SuccessThreshold: 3, MaxLatencyMS: 10000},
		FailureConditions:  storage.FailureConditionsPolicy{ProbeConsecutiveFailures: 3},
	}); err != nil {
		t.Fatalf("SaveMonitoringPolicy returned error: %v", err)
	}

	probeReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/accounts/101/probe", bytes.NewReader([]byte(`{}`)))
	probeRec := httptest.NewRecorder()
	server.ServeHTTP(probeRec, probeReq)
	if probeRec.Code != http.StatusOK {
		t.Fatalf("probe status = %d, body=%s", probeRec.Code, probeRec.Body.String())
	}
	var runResp responseEnvelope[storage.ProbeRunRecord]
	decodeResponse(t, probeRec, &runResp)
	if runResp.Data.Status != "passed" || runResp.Data.SuccessCount != 1 || runResp.Data.FailureCount != 1 || runResp.Data.RequiredSuccessCount != 1 {
		t.Fatalf("unexpected probe run response: %+v", runResp.Data)
	}
	if strings.Join(requestedModels, ",") != "gpt-a,gpt-b" {
		t.Fatalf("requested models = %+v, want policy order", requestedModels)
	}
	latestRun, ok, err := store.GetLatestProbeRun(context.Background(), createResp.Data.ID, 101)
	if err != nil || !ok || latestRun.ID == "" || latestRun.Status != "passed" {
		t.Fatalf("latest probe run = %+v ok=%v err=%v", latestRun, ok, err)
	}
}

func TestServerManualProbeSupportsAnthropicAndGemini(t *testing.T) {
	t.Parallel()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/messages":
			if got := r.Header.Get("x-api-key"); got != "sk-claude" {
				t.Fatalf("anthropic x-api-key = %q", got)
			}
			_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"pong"}]}`))
		case "/v1beta/models/gemini-2.5-flash:generateContent":
			if got := r.Header.Get("x-goog-api-key"); got != "sk-gemini" {
				t.Fatalf("gemini x-goog-api-key = %q", got)
			}
			_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"pong"}]}}]}`))
		default:
			t.Fatalf("unexpected upstream path: %s", r.URL.Path)
		}
	}))
	t.Cleanup(upstream.Close)

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)

	for _, tc := range []struct {
		name      string
		accountID int64
		platform  string
		apiKey    string
		model     string
	}{
		{name: "anthropic", accountID: 20, platform: "anthropic", apiKey: "sk-claude", model: "claude-3-5-sonnet-latest"},
		{name: "claude alias", accountID: 21, platform: "claude", apiKey: "sk-claude", model: "claude-3-5-sonnet-latest"},
		{name: "gemini", accountID: 30, platform: "gemini", apiKey: "sk-gemini", model: "gemini-2.5-flash"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(`{"account_id":` + strconv.FormatInt(tc.accountID, 10) + `,"platform":"` + tc.platform + `","base_url":"` + upstream.URL + `","api_key":"` + tc.apiKey + `","model":"` + tc.model + `"}`)
			probeReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/probe", bytes.NewReader(body))
			probeRec := httptest.NewRecorder()
			server.ServeHTTP(probeRec, probeReq)
			if probeRec.Code != http.StatusOK {
				t.Fatalf("probe status = %d, body=%s", probeRec.Code, probeRec.Body.String())
			}
			var probeResp responseEnvelope[probeResponse]
			decodeResponse(t, probeRec, &probeResp)
			if probeResp.Data.Status != probe.StatusOperational || probeResp.Data.Message != "pong" {
				t.Fatalf("unexpected probe response: %+v", probeResp.Data)
			}
		})
	}
}

func TestServerBatchProbeRunsOnlyAccountsNeedingProbeWithLinkedEncryptedKeys(t *testing.T) {
	t.Parallel()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("upstream path = %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer sk-linked" {
			t.Fatalf("authorization = %q, want linked key", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"pong"}}]}`))
	}))
	t.Cleanup(upstream.Close)

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	sealer, err := secret.NewAESGCMSealerFromString("0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatalf("NewAESGCMSealerFromString returned error: %v", err)
	}
	server := NewServer(Config{
		Store:        store,
		SecretSealer: sealer,
		SourceFactory: func(domain.Site) InventorySource {
			return staticSource{snapshot: domain.AssetSnapshot{
				Accounts: []domain.AccountAsset{
					{RemoteID: 10, Name: "idle", Platform: "openai", Status: "active", Schedulable: true, Priority: 20, GroupIDs: []int64{1}, AvailableModels: []string{"gpt-4.1-mini"}},
					{RemoteID: 11, Name: "busy", Platform: "openai", Status: "active", Schedulable: true, Priority: 20, GroupIDs: []int64{1}, AvailableModels: []string{"gpt-4.1-mini"}},
					{RemoteID: 12, Name: "no-key", Platform: "openai", Status: "active", Schedulable: true, Priority: 20, GroupIDs: []int64{1}, AvailableModels: []string{"gpt-4.1-mini"}},
				},
				Groups: []domain.GroupAsset{{RemoteID: 1, Name: "OpenAI", Platform: "openai", Status: "active"}},
			}}
		},
		SignalSourceFactory: func(domain.Site) PassiveSignalSource {
			return staticSignalSource{signals: map[int64]health.Signals{
				11: {SuccessCount: 20, ErrorCount: 0},
			}}
		},
	})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)
	syncReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/sync", nil)
	syncRec := httptest.NewRecorder()
	server.ServeHTTP(syncRec, syncReq)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("sync status = %d, body=%s", syncRec.Code, syncRec.Body.String())
	}
	keyReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/upstream-keys", bytes.NewReader([]byte(`{"name":"linked","platform":"openai","group_id":1,"key_plaintext":"sk-linked","source":"manual"}`)))
	keyRec := httptest.NewRecorder()
	server.ServeHTTP(keyRec, keyReq)
	if keyRec.Code != http.StatusCreated {
		t.Fatalf("create key status = %d, body=%s", keyRec.Code, keyRec.Body.String())
	}
	var keyResp responseEnvelope[upstreamKeyResponse]
	decodeResponse(t, keyRec, &keyResp)
	linkReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/upstream-keys/"+keyResp.Data.ID+"/links", bytes.NewReader([]byte(`{"accounts":[{"account_id":10,"account_name":"idle"}]}`)))
	linkRec := httptest.NewRecorder()
	server.ServeHTTP(linkRec, linkReq)
	if linkRec.Code != http.StatusOK {
		t.Fatalf("link status = %d, body=%s", linkRec.Code, linkRec.Body.String())
	}
	if _, err := store.SaveAccountControlState(context.Background(), storage.AccountControlStateRecord{
		SiteID:         createResp.Data.ID,
		AccountID:      10,
		MonitorEnabled: true,
		ControlState:   control.ControlStateObserving,
	}); err != nil {
		t.Fatalf("SaveAccountControlState returned error: %v", err)
	}

	body := []byte(`{"platform":"openai","base_url":"` + upstream.URL + `","max_accounts":10}`)
	probeReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/probe/batch", bytes.NewReader(body))
	probeRec := httptest.NewRecorder()
	server.ServeHTTP(probeRec, probeReq)
	if probeRec.Code != http.StatusOK {
		t.Fatalf("batch probe status = %d, body=%s", probeRec.Code, probeRec.Body.String())
	}
	var batchResp responseEnvelope[batchProbeResponse]
	decodeResponse(t, probeRec, &batchResp)
	if batchResp.Data.ProbedCount != 1 || batchResp.Data.SkippedCount != 0 || batchResp.Data.FailedCount != 0 {
		t.Fatalf("unexpected batch probe response: %+v", batchResp.Data)
	}
	if len(batchResp.Data.Results) != 1 || batchResp.Data.Results[0].AccountID != 10 || batchResp.Data.Results[0].Status != probe.StatusOperational {
		t.Fatalf("unexpected batch probe results: %+v", batchResp.Data.Results)
	}
	if latest, ok, err := store.GetLatestProbeRun(context.Background(), createResp.Data.ID, 10); err != nil || !ok || latest.Status != control.ProbeRunStatusPassed {
		t.Fatalf("latest probe run = %+v ok=%v err=%v", latest, ok, err)
	}
	if _, ok, _ := store.GetLatestProbeRun(context.Background(), createResp.Data.ID, 11); ok {
		t.Fatalf("account 11 should not be probed because monitoring is disabled")
	}
}

func TestServerAutomaticallyDispatchesAlertWhenEventIsCreated(t *testing.T) {
	t.Parallel()

	received := []map[string]any{}
	webhook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatalf("decode webhook payload: %v", err)
		}
		received = append(received, payload)
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(webhook.Close)

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)

	channelBody := []byte(`{"name":"Ops Webhook","type":"webhook","endpoint_url":"` + webhook.URL + `"}`)
	channelReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/alert-channels", bytes.NewReader(channelBody))
	channelRec := httptest.NewRecorder()
	server.ServeHTTP(channelRec, channelReq)
	if channelRec.Code != http.StatusCreated {
		t.Fatalf("create alert channel status = %d, body=%s", channelRec.Code, channelRec.Body.String())
	}

	balanceBody := []byte(`{"available_credit":10,"source":"manual","burn_rate_1h":10,"burn_rate_6h":10,"burn_rate_24h":10}`)
	balanceReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/balance-samples", bytes.NewReader(balanceBody))
	balanceRec := httptest.NewRecorder()
	server.ServeHTTP(balanceRec, balanceReq)
	if balanceRec.Code != http.StatusCreated {
		t.Fatalf("create balance sample status = %d, body=%s", balanceRec.Code, balanceRec.Body.String())
	}
	secondBalanceReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/balance-samples", bytes.NewReader(balanceBody))
	secondBalanceRec := httptest.NewRecorder()
	server.ServeHTTP(secondBalanceRec, secondBalanceReq)
	if secondBalanceRec.Code != http.StatusCreated {
		t.Fatalf("second create balance sample status = %d, body=%s", secondBalanceRec.Code, secondBalanceRec.Body.String())
	}

	if len(received) != 1 {
		t.Fatalf("webhook delivery count = %d, want duplicate balance_low suppressed: %+v", len(received), received)
	}
	eventPayload, ok := received[0]["event"].(map[string]any)
	if !ok || eventPayload["event_type"] != "balance_low" {
		t.Fatalf("received webhook payload = %+v, want automatic balance_low dispatch", received)
	}
	deliveries, err := store.ListAlertDeliveries(context.Background(), createResp.Data.ID, 20)
	if err != nil {
		t.Fatalf("ListAlertDeliveries returned error: %v", err)
	}
	if len(deliveries) != 1 || !deliveries[0].Success || deliveries[0].EventID == "" {
		t.Fatalf("deliveries = %+v, want one automatic successful delivery after suppression", deliveries)
	}
}

func TestServerRunDecisionsReturnsShadowPlan(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	target := &recordingTarget{updates: map[int64][]int{}}
	server := NewServer(Config{
		Store: store,
		SourceFactory: func(domain.Site) InventorySource {
			return staticSource{snapshot: domain.AssetSnapshot{
				Accounts: []domain.AccountAsset{{
					RemoteID:    20,
					Name:        "bad-openai",
					Platform:    "openai",
					Status:      "active",
					Schedulable: true,
					Priority:    20,
				}},
			}}
		},
		SignalSourceFactory: func(domain.Site) PassiveSignalSource {
			return staticSignalSource{signals: map[int64]health.Signals{
				20: {SuccessCount: 1, ErrorCount: 20},
			}}
		},
		ActuatorTargetFactory: func(domain.Site) actuator.Target {
			return target
		},
	})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)

	syncReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/sync", nil)
	syncRec := httptest.NewRecorder()
	server.ServeHTTP(syncRec, syncReq)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("sync status = %d, body=%s", syncRec.Code, syncRec.Body.String())
	}

	decisionReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/decisions/run", nil)
	decisionRec := httptest.NewRecorder()
	server.ServeHTTP(decisionRec, decisionReq)
	if decisionRec.Code != http.StatusOK {
		t.Fatalf("decision status = %d, body=%s", decisionRec.Code, decisionRec.Body.String())
	}
	var decisionResp responseEnvelope[decisionResponse]
	decodeResponse(t, decisionRec, &decisionResp)
	if decisionResp.Data.Mode != "shadow" || len(decisionResp.Data.Actions) != 1 {
		t.Fatalf("unexpected decision response: %+v", decisionResp.Data)
	}
	if decisionResp.Data.ID == "" {
		t.Fatalf("decision plan ID is empty: %+v", decisionResp.Data)
	}
	if decisionResp.Data.Actions[0].AccountID != 20 || decisionResp.Data.Actions[0].ActionType == "" {
		t.Fatalf("unexpected decision action: %+v", decisionResp.Data.Actions[0])
	}

	eventsReq := httptest.NewRequest(http.MethodGet, "/api/sites/"+createResp.Data.ID+"/events", nil)
	eventsRec := httptest.NewRecorder()
	server.ServeHTTP(eventsRec, eventsReq)
	if eventsRec.Code != http.StatusOK {
		t.Fatalf("events status = %d, body=%s", eventsRec.Code, eventsRec.Body.String())
	}
	var eventsResp responseEnvelope[[]eventResponse]
	decodeResponse(t, eventsRec, &eventsResp)
	if len(eventsResp.Data) != 1 || eventsResp.Data[0].EventType != "decision_generated" {
		t.Fatalf("unexpected events response: %+v", eventsResp.Data)
	}
	if eventsResp.Data[0].Title != "调度方案已生成" {
		t.Fatalf("decision event title = %q, want Chinese title", eventsResp.Data[0].Title)
	}
	if eventsResp.Data[0].Message != "已生成 1 个调度动作" {
		t.Fatalf("decision event message = %q, want Chinese message", eventsResp.Data[0].Message)
	}

	applyBody := []byte(`{"plan_id":"` + decisionResp.Data.ID + `","mode":"dry_run","idempotency_key":"apply-1"}`)
	applyReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/actuator/apply", bytes.NewReader(applyBody))
	applyRec := httptest.NewRecorder()
	server.ServeHTTP(applyRec, applyReq)
	if applyRec.Code != http.StatusOK {
		t.Fatalf("apply status = %d, body=%s", applyRec.Code, applyRec.Body.String())
	}
	var applyResp responseEnvelope[applyResponse]
	decodeResponse(t, applyRec, &applyResp)
	if applyResp.Data.ID == "" || applyResp.Data.Mode != "dry_run" || len(applyResp.Data.Results) != 1 {
		t.Fatalf("unexpected apply response: %+v", applyResp.Data)
	}
	if _, err := store.SaveAccountControlState(context.Background(), storage.AccountControlStateRecord{
		SiteID:         createResp.Data.ID,
		AccountID:      20,
		MonitorEnabled: true,
		Managed:        true,
		ControlState:   control.ControlStateSuspect,
	}); err != nil {
		t.Fatalf("SaveAccountControlState returned error: %v", err)
	}

	canaryBody := []byte(`{"plan_id":"` + decisionResp.Data.ID + `","mode":"canary","idempotency_key":"apply-2"}`)
	canaryReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/actuator/apply", bytes.NewReader(canaryBody))
	canaryRec := httptest.NewRecorder()
	server.ServeHTTP(canaryRec, canaryReq)
	if canaryRec.Code != http.StatusOK {
		t.Fatalf("canary apply status = %d, body=%s", canaryRec.Code, canaryRec.Body.String())
	}
	var canaryResp responseEnvelope[applyResponse]
	decodeResponse(t, canaryRec, &canaryResp)
	if canaryResp.Data.Status != "applied" || target.updates[20][0] != 80 {
		t.Fatalf("unexpected canary response=%+v target=%+v", canaryResp.Data, target.updates)
	}

	rollbackBody := []byte(`{"run_id":"` + canaryResp.Data.ID + `"}`)
	rollbackReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/actuator/rollback", bytes.NewReader(rollbackBody))
	rollbackRec := httptest.NewRecorder()
	server.ServeHTTP(rollbackRec, rollbackReq)
	if rollbackRec.Code != http.StatusOK {
		t.Fatalf("rollback status = %d, body=%s", rollbackRec.Code, rollbackRec.Body.String())
	}
	var rollbackResp responseEnvelope[applyResponse]
	decodeResponse(t, rollbackRec, &rollbackResp)
	if rollbackResp.Data.Status != "rolled_back" || target.updates[20][1] != 20 {
		t.Fatalf("unexpected rollback response=%+v target=%+v", rollbackResp.Data, target.updates)
	}

	runsReq := httptest.NewRequest(http.MethodGet, "/api/sites/"+createResp.Data.ID+"/actuator/runs?limit=2", nil)
	runsRec := httptest.NewRecorder()
	server.ServeHTTP(runsRec, runsReq)
	if runsRec.Code != http.StatusOK {
		t.Fatalf("actuator runs status = %d, body=%s", runsRec.Code, runsRec.Body.String())
	}
	var runsResp responseEnvelope[[]applyResponse]
	decodeResponse(t, runsRec, &runsResp)
	if len(runsResp.Data) != 2 || runsResp.Data[0].Status != "rolled_back" || runsResp.Data[1].Status != "applied" {
		t.Fatalf("unexpected actuator runs response: %+v", runsResp.Data)
	}
}

func TestServerRunDecisionsCanUseCostFirstRebalance(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{
		Store: store,
		SourceFactory: func(domain.Site) InventorySource {
			return staticSource{snapshot: domain.AssetSnapshot{
				Accounts: []domain.AccountAsset{{
					RemoteID:    100,
					Name:        "cheap-openai",
					Platform:    "openai",
					Status:      "active",
					Schedulable: true,
					Priority:    40,
					GroupIDs:    []int64{1},
				}, {
					RemoteID:    200,
					Name:        "stable-expensive-openai",
					Platform:    "openai",
					Status:      "active",
					Schedulable: true,
					Priority:    40,
					GroupIDs:    []int64{2},
				}},
				Groups: []domain.GroupAsset{{
					RemoteID:       1,
					Name:           "Cheap",
					Platform:       "openai",
					RateMultiplier: 0.2,
					Status:         "active",
				}, {
					RemoteID:       2,
					Name:           "Expensive",
					Platform:       "openai",
					RateMultiplier: 0.8,
					Status:         "active",
				}},
			}}
		},
		SignalSourceFactory: func(domain.Site) PassiveSignalSource {
			return staticSignalSource{signals: map[int64]health.Signals{
				100: {SuccessCount: 20, ErrorCount: 0},
				200: {SuccessCount: 20, ErrorCount: 0},
			}}
		},
	})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)

	syncReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/sync", nil)
	syncRec := httptest.NewRecorder()
	server.ServeHTTP(syncRec, syncReq)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("sync status = %d, body=%s", syncRec.Code, syncRec.Body.String())
	}
	for _, accountID := range []int64{100, 200} {
		if _, err := store.SaveAccountControlState(context.Background(), storage.AccountControlStateRecord{
			SiteID:         createResp.Data.ID,
			AccountID:      accountID,
			MonitorEnabled: true,
			Managed:        true,
			ControlState:   control.ControlStateManagedHealthy,
		}); err != nil {
			t.Fatalf("SaveAccountControlState returned error: %v", err)
		}
	}
	for _, body := range [][]byte{
		[]byte(`{"name":"cheap key","platform":"openai","group_id":1,"group_name":"Cheap","group_rate_multiplier":0.2,"recharge_ratio_cny_per_usdt":7.2}`),
		[]byte(`{"name":"expensive key","platform":"openai","group_id":2,"group_name":"Expensive","group_rate_multiplier":0.8,"recharge_ratio_cny_per_usdt":7.2}`),
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/upstream-keys", bytes.NewReader(body))
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create upstream key status = %d, body=%s", rec.Code, rec.Body.String())
		}
	}

	decisionReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/decisions/run", bytes.NewReader([]byte(`{"mode":"cost_first","healthy_priority_buckets":[10,60]}`)))
	decisionRec := httptest.NewRecorder()
	server.ServeHTTP(decisionRec, decisionReq)
	if decisionRec.Code != http.StatusOK {
		t.Fatalf("decision status = %d, body=%s", decisionRec.Code, decisionRec.Body.String())
	}
	var decisionResp responseEnvelope[decisionResponse]
	decodeResponse(t, decisionRec, &decisionResp)
	assertDecisionAction(t, findDecisionAction(t, decisionResp.Data.Actions, 100), 100, decision.ActionPriorityRebalance, 10)
	assertDecisionAction(t, findDecisionAction(t, decisionResp.Data.Actions, 200), 200, decision.ActionPriorityRebalance, 60)
}

func TestServerRunDecisionsUsesSavedGlobalPolicyByDefault(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{
		Store: store,
		SourceFactory: func(domain.Site) InventorySource {
			return staticSource{snapshot: domain.AssetSnapshot{
				Accounts: []domain.AccountAsset{{
					RemoteID:    100,
					Name:        "cheap-openai",
					Platform:    "openai",
					Status:      "active",
					Schedulable: true,
					Priority:    40,
					GroupIDs:    []int64{1},
				}, {
					RemoteID:    200,
					Name:        "stable-expensive-openai",
					Platform:    "openai",
					Status:      "active",
					Schedulable: true,
					Priority:    40,
					GroupIDs:    []int64{2},
				}},
			}}
		},
		SignalSourceFactory: func(domain.Site) PassiveSignalSource {
			return staticSignalSource{signals: map[int64]health.Signals{
				100: {SuccessCount: 20, ErrorCount: 0},
				200: {SuccessCount: 20, ErrorCount: 0},
			}}
		},
	})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)

	policyReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/policies", bytes.NewReader([]byte(`{"name":"Global cost first","scope":"global","mode":"cost_first","healthy_priority_buckets":[10,60]}`)))
	policyRec := httptest.NewRecorder()
	server.ServeHTTP(policyRec, policyReq)
	if policyRec.Code != http.StatusCreated {
		t.Fatalf("create policy status = %d, body=%s", policyRec.Code, policyRec.Body.String())
	}
	syncReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/sync", nil)
	syncRec := httptest.NewRecorder()
	server.ServeHTTP(syncRec, syncReq)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("sync status = %d, body=%s", syncRec.Code, syncRec.Body.String())
	}
	for _, accountID := range []int64{100, 200} {
		if _, err := store.SaveAccountControlState(context.Background(), storage.AccountControlStateRecord{
			SiteID:         createResp.Data.ID,
			AccountID:      accountID,
			MonitorEnabled: true,
			Managed:        true,
			ControlState:   control.ControlStateManagedHealthy,
		}); err != nil {
			t.Fatalf("SaveAccountControlState returned error: %v", err)
		}
	}
	for _, body := range [][]byte{
		[]byte(`{"name":"cheap key","platform":"openai","group_id":1,"group_name":"Cheap","group_rate_multiplier":0.2,"recharge_ratio_cny_per_usdt":7.2}`),
		[]byte(`{"name":"expensive key","platform":"openai","group_id":2,"group_name":"Expensive","group_rate_multiplier":0.8,"recharge_ratio_cny_per_usdt":7.2}`),
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/upstream-keys", bytes.NewReader(body))
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create upstream key status = %d, body=%s", rec.Code, rec.Body.String())
		}
	}

	decisionReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/decisions/run", nil)
	decisionRec := httptest.NewRecorder()
	server.ServeHTTP(decisionRec, decisionReq)
	if decisionRec.Code != http.StatusOK {
		t.Fatalf("decision status = %d, body=%s", decisionRec.Code, decisionRec.Body.String())
	}
	var decisionResp responseEnvelope[decisionResponse]
	decodeResponse(t, decisionRec, &decisionResp)
	assertDecisionAction(t, findDecisionAction(t, decisionResp.Data.Actions, 100), 100, decision.ActionPriorityRebalance, 10)
	assertDecisionAction(t, findDecisionAction(t, decisionResp.Data.Actions, 200), 200, decision.ActionPriorityRebalance, 60)
}

func TestServerHealthUsesSavedGlobalProbePolicy(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{
		Store: store,
		SourceFactory: func(domain.Site) InventorySource {
			return staticSource{snapshot: domain.AssetSnapshot{
				Accounts: []domain.AccountAsset{{
					RemoteID:    10,
					Name:        "recovering-openai",
					Platform:    "openai",
					Status:      "active",
					Schedulable: true,
					Priority:    90,
				}},
			}}
		},
		SignalSourceFactory: func(domain.Site) PassiveSignalSource {
			return staticSignalSource{signals: map[int64]health.Signals{}}
		},
	})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)
	policyReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/policies", bytes.NewReader([]byte(`{"name":"Global probe off","scope":"global","probe":{"enabled":false}}`)))
	policyRec := httptest.NewRecorder()
	server.ServeHTTP(policyRec, policyReq)
	if policyRec.Code != http.StatusCreated {
		t.Fatalf("create policy status = %d, body=%s", policyRec.Code, policyRec.Body.String())
	}
	syncReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/sync", nil)
	syncRec := httptest.NewRecorder()
	server.ServeHTTP(syncRec, syncReq)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("sync status = %d, body=%s", syncRec.Code, syncRec.Body.String())
	}
	record, ok, err := store.GetLatestInventory(context.Background(), createResp.Data.ID)
	if err != nil || !ok || len(record.Inventory.Accounts) != 1 {
		t.Fatalf("GetLatestInventory = %+v ok=%v err=%v", record, ok, err)
	}
	record.Inventory.Accounts[0].HealthState = "ejected"
	record.Inventory.Accounts[0].StabilityScore = 35
	if err := store.SaveInventory(context.Background(), createResp.Data.ID, record.Inventory); err != nil {
		t.Fatalf("SaveInventory returned error: %v", err)
	}

	healthReq := httptest.NewRequest(http.MethodGet, "/api/sites/"+createResp.Data.ID+"/health", nil)
	healthRec := httptest.NewRecorder()
	server.ServeHTTP(healthRec, healthReq)
	if healthRec.Code != http.StatusOK {
		t.Fatalf("health status = %d, body=%s", healthRec.Code, healthRec.Body.String())
	}
	var healthResp responseEnvelope[healthResponse]
	decodeResponse(t, healthRec, &healthResp)
	if len(healthResp.Data.Accounts) != 1 {
		t.Fatalf("health accounts = %+v", healthResp.Data.Accounts)
	}
	if healthResp.Data.Accounts[0].NeedsProbe {
		t.Fatalf("NeedsProbe = true, want saved global probe.enabled=false to disable probe request")
	}
}

func TestServerHealthDoesNotDisableProbeWhenPolicyLeavesProbeEnabledUnconfigured(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{
		Store: store,
		SourceFactory: func(domain.Site) InventorySource {
			return staticSource{snapshot: domain.AssetSnapshot{
				Accounts: []domain.AccountAsset{{
					RemoteID:    10,
					Name:        "idle-openai",
					Platform:    "openai",
					Status:      "active",
					Schedulable: true,
					Priority:    40,
				}},
			}}
		},
		SignalSourceFactory: func(domain.Site) PassiveSignalSource {
			return staticSignalSource{signals: map[int64]health.Signals{}}
		},
	})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)
	policyReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/policies", bytes.NewReader([]byte(`{"name":"Global cost first","scope":"global","mode":"cost_first"}`)))
	policyRec := httptest.NewRecorder()
	server.ServeHTTP(policyRec, policyReq)
	if policyRec.Code != http.StatusCreated {
		t.Fatalf("create policy status = %d, body=%s", policyRec.Code, policyRec.Body.String())
	}
	syncReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/sync", nil)
	syncRec := httptest.NewRecorder()
	server.ServeHTTP(syncRec, syncReq)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("sync status = %d, body=%s", syncRec.Code, syncRec.Body.String())
	}
	if _, err := store.SaveAccountControlState(context.Background(), storage.AccountControlStateRecord{
		SiteID:         createResp.Data.ID,
		AccountID:      10,
		MonitorEnabled: true,
		ControlState:   control.ControlStateObserving,
	}); err != nil {
		t.Fatalf("SaveAccountControlState returned error: %v", err)
	}

	healthReq := httptest.NewRequest(http.MethodGet, "/api/sites/"+createResp.Data.ID+"/health", nil)
	healthRec := httptest.NewRecorder()
	server.ServeHTTP(healthRec, healthReq)
	if healthRec.Code != http.StatusOK {
		t.Fatalf("health status = %d, body=%s", healthRec.Code, healthRec.Body.String())
	}
	var healthResp responseEnvelope[healthResponse]
	decodeResponse(t, healthRec, &healthResp)
	if len(healthResp.Data.Accounts) != 1 {
		t.Fatalf("health accounts = %+v", healthResp.Data.Accounts)
	}
	if !healthResp.Data.Accounts[0].NeedsProbe {
		t.Fatalf("NeedsProbe = false, want default probe fallback when policy does not explicitly configure probe.enabled")
	}
}

func TestServerHealthUsesConfiguredPassiveDetectionWindow(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	signals := &recordingPassiveSignalSource{signals: map[int64]health.Signals{
		10: {SuccessCount: 20},
	}}
	server := NewServer(Config{
		Store: store,
		SourceFactory: func(domain.Site) InventorySource {
			return staticSource{snapshot: domain.AssetSnapshot{
				Accounts: []domain.AccountAsset{{
					RemoteID:    10,
					Name:        "openai",
					Platform:    "openai",
					Status:      "active",
					Schedulable: true,
					Priority:    40,
				}},
			}}
		},
		SignalSourceFactory: func(domain.Site) PassiveSignalSource {
			return signals
		},
	})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)
	policyReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/policies", bytes.NewReader([]byte(`{"name":"Long passive window","scope":"global","passive_detection":{"window_seconds":900}}`)))
	policyRec := httptest.NewRecorder()
	server.ServeHTTP(policyRec, policyReq)
	if policyRec.Code != http.StatusCreated {
		t.Fatalf("create policy status = %d, body=%s", policyRec.Code, policyRec.Body.String())
	}
	syncReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/sync", nil)
	syncRec := httptest.NewRecorder()
	server.ServeHTTP(syncRec, syncReq)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("sync status = %d, body=%s", syncRec.Code, syncRec.Body.String())
	}

	healthReq := httptest.NewRequest(http.MethodGet, "/api/sites/"+createResp.Data.ID+"/health", nil)
	healthRec := httptest.NewRecorder()
	server.ServeHTTP(healthRec, healthReq)
	if healthRec.Code != http.StatusOK {
		t.Fatalf("health status = %d, body=%s", healthRec.Code, healthRec.Body.String())
	}
	if len(signals.queries) != 0 {
		t.Fatalf("query count = %d, want 0 because health scoring no longer reads passive signals", len(signals.queries))
	}
}

func TestServerProcessesDueRestoreSchedules(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	target := &recordingTarget{updates: map[int64][]int{}}
	server := NewServer(Config{
		Store: store,
		ActuatorTargetFactory: func(domain.Site) actuator.Target {
			return target
		},
	})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)
	if _, err := store.SaveAccountControlState(context.Background(), storage.AccountControlStateRecord{
		SiteID:         createResp.Data.ID,
		AccountID:      10,
		MonitorEnabled: true,
		Managed:        true,
		ControlState:   control.ControlStateTempUnschedulable,
	}); err != nil {
		t.Fatalf("SaveAccountControlState returned error: %v", err)
	}
	plan, err := store.SaveDecisionPlan(context.Background(), storage.DecisionPlanRecord{
		SiteID: createResp.Data.ID,
		Mode:   "shadow",
		Actions: []storage.DecisionActionRecord{{
			AccountID:       10,
			AccountName:     "openai-01",
			ActionType:      "temp_unschedulable",
			CurrentPriority: 20,
			TargetPriority:  90,
			TTLSeconds:      1,
		}},
	})
	if err != nil {
		t.Fatalf("SaveDecisionPlan returned error: %v", err)
	}

	applyBody := []byte(`{"plan_id":"` + plan.ID + `","mode":"canary","idempotency_key":"temp-1"}`)
	applyReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/actuator/apply", bytes.NewReader(applyBody))
	applyRec := httptest.NewRecorder()
	server.ServeHTTP(applyRec, applyReq)
	if applyRec.Code != http.StatusOK {
		t.Fatalf("apply status = %d, body=%s", applyRec.Code, applyRec.Body.String())
	}
	if target.updates[10][0] != 90 {
		t.Fatalf("updates after apply = %+v, want priority 90", target.updates)
	}

	restoreBody := []byte(`{"now":"` + time.Now().Add(2*time.Second).UTC().Format(time.RFC3339) + `"}`)
	restoreReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/actuator/restore-due", bytes.NewReader(restoreBody))
	restoreRec := httptest.NewRecorder()
	server.ServeHTTP(restoreRec, restoreReq)
	if restoreRec.Code != http.StatusOK {
		t.Fatalf("restore-due status = %d, body=%s", restoreRec.Code, restoreRec.Body.String())
	}
	var restoreResp responseEnvelope[applyResponse]
	decodeResponse(t, restoreRec, &restoreResp)
	if restoreResp.Data.Status != "restored" || target.updates[10][1] != 20 {
		t.Fatalf("restore response=%+v target=%+v, want restored priority 20", restoreResp.Data, target.updates)
	}
}

func TestServerApplyRecoverPlanCallsActuatorTarget(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	target := &recordingTarget{updates: map[int64][]int{}}
	server := NewServer(Config{
		Store: store,
		ActuatorTargetFactory: func(domain.Site) actuator.Target {
			return target
		},
	})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)
	if _, err := store.SaveAccountControlState(context.Background(), storage.AccountControlStateRecord{
		SiteID:         createResp.Data.ID,
		AccountID:      10,
		MonitorEnabled: true,
		Managed:        true,
		ControlState:   control.ControlStateRecovering,
	}); err != nil {
		t.Fatalf("SaveAccountControlState returned error: %v", err)
	}
	plan, err := store.SaveDecisionPlan(context.Background(), storage.DecisionPlanRecord{
		SiteID: createResp.Data.ID,
		Mode:   "shadow",
		Actions: []storage.DecisionActionRecord{{
			AccountID:       10,
			AccountName:     "openai-01",
			ActionType:      "recover",
			CurrentPriority: 90,
			TargetPriority:  20,
		}},
	})
	if err != nil {
		t.Fatalf("SaveDecisionPlan returned error: %v", err)
	}

	applyBody := []byte(`{"plan_id":"` + plan.ID + `","mode":"auto","idempotency_key":"recover-1"}`)
	applyReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/actuator/apply", bytes.NewReader(applyBody))
	applyRec := httptest.NewRecorder()
	server.ServeHTTP(applyRec, applyReq)
	if applyRec.Code != http.StatusOK {
		t.Fatalf("apply status = %d, body=%s", applyRec.Code, applyRec.Body.String())
	}
	var applyResp responseEnvelope[applyResponse]
	decodeResponse(t, applyRec, &applyResp)
	if applyResp.Data.Status != actuator.StatusApplied || len(applyResp.Data.Results) != 1 {
		t.Fatalf("unexpected apply response: %+v", applyResp.Data)
	}
	if len(target.recovered) != 1 || target.recovered[0] != 10 {
		t.Fatalf("target recovered = %+v, want account 10", target.recovered)
	}
	if len(target.updates[10]) != 0 {
		t.Fatalf("priority updates for recover = %+v, want none", target.updates[10])
	}
}

func TestServerSyncsBalanceSampleFromExistingAdminAPIAdapter(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{
		Store: store,
		BalanceSourceFactory: func(domain.Site) BalanceSource {
			return staticBalanceSource{sample: storage.BalanceSampleRecord{
				AvailableCredit: 100,
				Source:          "api",
				BurnRate1H:      12.5,
				BurnRate6H:      12.5,
				BurnRate24H:     12.5,
			}}
		},
	})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)

	syncReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/balance/sync", nil)
	syncRec := httptest.NewRecorder()
	server.ServeHTTP(syncRec, syncReq)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("balance sync status = %d, body=%s", syncRec.Code, syncRec.Body.String())
	}
	var syncResp responseEnvelope[balanceSampleResponse]
	decodeResponse(t, syncRec, &syncResp)
	if syncResp.Data.Source != "api" || syncResp.Data.AvailableCredit != 100 || syncResp.Data.ETAHours != 8 {
		t.Fatalf("unexpected synced balance sample: %+v", syncResp.Data)
	}
}

func TestServerSyncsGroupCostsFromExistingAdminAPIAdapter(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	snapshot := domain.AssetSnapshot{
		Groups: []domain.GroupAsset{{
			RemoteID:       1,
			Name:           "OpenAI Fast",
			Platform:       "openai",
			RateMultiplier: 0.18,
			Status:         "active",
		}, {
			RemoteID:       2,
			Name:           "Claude Stable",
			Platform:       "claude",
			RateMultiplier: 0.32,
			Status:         "active",
		}},
	}
	server := NewServer(Config{
		Store: store,
		SourceFactory: func(domain.Site) InventorySource {
			return staticSource{snapshot: snapshot}
		},
	})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)

	syncBody := []byte(`{"recharge_ratio_cny_per_usdt":7.2}`)
	syncReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/upstream-keys/sync-groups", bytes.NewReader(syncBody))
	syncRec := httptest.NewRecorder()
	server.ServeHTTP(syncRec, syncReq)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("group cost sync status = %d, body=%s", syncRec.Code, syncRec.Body.String())
	}
	var syncResp responseEnvelope[[]upstreamKeyResponse]
	decodeResponse(t, syncRec, &syncResp)
	if len(syncResp.Data) != 2 {
		t.Fatalf("synced group costs length = %d, want 2: %+v", len(syncResp.Data), syncResp.Data)
	}
	openAIKey := findUpstreamKeyByGroupID(t, syncResp.Data, 1)
	if openAIKey.Name != "Group: OpenAI Fast" || openAIKey.Source != "api_group_sync" || openAIKey.CostCNYPerUSD != 1.296 {
		t.Fatalf("unexpected OpenAI synced key: %+v", openAIKey)
	}

	snapshot.Groups[0].RateMultiplier = 0.2
	secondReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/upstream-keys/sync-groups", bytes.NewReader(syncBody))
	secondRec := httptest.NewRecorder()
	server.ServeHTTP(secondRec, secondReq)
	if secondRec.Code != http.StatusOK {
		t.Fatalf("second group cost sync status = %d, body=%s", secondRec.Code, secondRec.Body.String())
	}
	var secondResp responseEnvelope[[]upstreamKeyResponse]
	decodeResponse(t, secondRec, &secondResp)
	updatedOpenAIKey := findUpstreamKeyByGroupID(t, secondResp.Data, 1)
	if updatedOpenAIKey.ID != openAIKey.ID {
		t.Fatalf("synced key ID = %q, want original %q", updatedOpenAIKey.ID, openAIKey.ID)
	}
	if !testFloatEqual(updatedOpenAIKey.CostCNYPerUSD, 1.44) {
		t.Fatalf("updated OpenAI cost = %f, want 1.44", updatedOpenAIKey.CostCNYPerUSD)
	}
	keys, err := store.ListUpstreamKeys(context.Background(), createResp.Data.ID)
	if err != nil {
		t.Fatalf("ListUpstreamKeys returned error: %v", err)
	}
	if len(keys) != 2 {
		t.Fatalf("stored upstream keys length = %d, want no duplicates: %+v", len(keys), keys)
	}
	snapshots, err := store.ListCostSnapshots(context.Background(), openAIKey.ID)
	if err != nil {
		t.Fatalf("ListCostSnapshots returned error: %v", err)
	}
	if len(snapshots) != 2 {
		t.Fatalf("OpenAI cost snapshots length = %d, want initial and changed snapshots: %+v", len(snapshots), snapshots)
	}
}

func TestServerSavesMonitoringPolicyWithDefaults(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)

	policyReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/policies", bytes.NewReader([]byte(`{"name":"OpenAI default","scope":"platform","platform":"openai"}`)))
	policyRec := httptest.NewRecorder()
	server.ServeHTTP(policyRec, policyReq)
	if policyRec.Code != http.StatusCreated {
		t.Fatalf("create policy status = %d, body=%s", policyRec.Code, policyRec.Body.String())
	}
	var policyResp responseEnvelope[policyResponse]
	decodeResponse(t, policyRec, &policyResp)
	if policyResp.Data.ID == "" || policyResp.Data.Scope != "platform" || policyResp.Data.Platform != "openai" {
		t.Fatalf("unexpected policy response: %+v", policyResp.Data)
	}
	if policyResp.Data.PassiveDetection.WindowSeconds != 300 || policyResp.Data.PassiveDetection.MinSamples != 10 {
		t.Fatalf("passive defaults not applied: %+v", policyResp.Data.PassiveDetection)
	}
	if !policyResp.Data.Probe.Enabled || policyResp.Data.Probe.Strategy != "passive_first" || policyResp.Data.Probe.TimeoutMS != 10000 {
		t.Fatalf("probe defaults not applied: %+v", policyResp.Data.Probe)
	}
	if len(policyResp.Data.FailureConditions.ProbeFailureStatusCodes) == 0 || policyResp.Data.FailureAction.DurationSeconds != 300 {
		t.Fatalf("failure defaults not applied: conditions=%+v action=%+v", policyResp.Data.FailureConditions, policyResp.Data.FailureAction)
	}
	if policyResp.Data.RecoveryConditions.SuccessThreshold != 3 || !policyResp.Data.RecoveryAction.RestorePriority {
		t.Fatalf("recovery defaults not applied: conditions=%+v action=%+v", policyResp.Data.RecoveryConditions, policyResp.Data.RecoveryAction)
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/sites/"+createResp.Data.ID+"/policies", nil)
	listRec := httptest.NewRecorder()
	server.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list policies status = %d, body=%s", listRec.Code, listRec.Body.String())
	}
	var listResp responseEnvelope[[]policyResponse]
	decodeResponse(t, listRec, &listResp)
	if len(listResp.Data) != 1 || listResp.Data[0].ID != policyResp.Data.ID {
		t.Fatalf("unexpected policy list: %+v", listResp.Data)
	}
}

func TestServerMonitoringPolicyPreservesExplicitEmptyModels(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)

	body := []byte(`{"name":"No model limit","scope":"global","probe":{"models":[]}}`)
	policyReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/policies", bytes.NewReader(body))
	policyRec := httptest.NewRecorder()
	server.ServeHTTP(policyRec, policyReq)
	if policyRec.Code != http.StatusCreated {
		t.Fatalf("create policy status = %d, body=%s", policyRec.Code, policyRec.Body.String())
	}
	var policyResp responseEnvelope[policyResponse]
	decodeResponse(t, policyRec, &policyResp)
	if policyResp.Data.Probe.Models == nil || len(policyResp.Data.Probe.Models) != 0 {
		t.Fatalf("probe models = %#v, want explicit empty slice", policyResp.Data.Probe.Models)
	}
}

func TestServerCreatesControlPolicyWithUserFacingFields(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)

	body := []byte(`{
		"name":"Low frequency account",
		"scope":"account",
		"account_id":101,
		"check_interval_seconds":900,
		"recovery_check_interval_seconds":1200,
		"failure_threshold":2,
		"temporary_disable_after_failures":6,
		"temporary_disable_duration_seconds":1800,
		"models":["gpt-4.1-mini","gpt-4o-mini"],
		"max_models_per_round":2,
		"min_success_model_count":1,
		"request_timeout_ms":15000,
		"latency_threshold_ms":10000,
		"recovery_success_threshold":4
	}`)
	policyReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/policies", bytes.NewReader(body))
	policyRec := httptest.NewRecorder()
	server.ServeHTTP(policyRec, policyReq)
	if policyRec.Code != http.StatusCreated {
		t.Fatalf("create control policy status = %d, body=%s", policyRec.Code, policyRec.Body.String())
	}
	var policyResp responseEnvelope[policyResponse]
	decodeResponse(t, policyRec, &policyResp)
	if policyResp.Data.Scope != "account" || policyResp.Data.AccountID != 101 {
		t.Fatalf("unexpected policy scope/account: %+v", policyResp.Data)
	}
	if policyResp.Data.CheckIntervalSeconds != 900 ||
		policyResp.Data.RecoveryCheckIntervalSeconds != 1200 ||
		policyResp.Data.FailureConditions.ProbeConsecutiveFailures != 2 ||
		policyResp.Data.TemporaryDisableAfterFailures != 6 ||
		policyResp.Data.TemporaryDisableDurationSeconds != 1800 ||
		policyResp.Data.Probe.TimeoutMS != 15000 ||
		policyResp.Data.Probe.MaxModelsPerRound != 2 ||
		policyResp.Data.MinSuccessModelCount != 1 ||
		policyResp.Data.LatencyThresholdMS != 10000 ||
		policyResp.Data.RecoveryConditions.SuccessThreshold != 4 {
		t.Fatalf("control policy fields not persisted: %+v", policyResp.Data)
	}
	if len(policyResp.Data.Probe.Models) != 2 || policyResp.Data.Probe.Models[0] != "gpt-4.1-mini" {
		t.Fatalf("probe models not persisted: %+v", policyResp.Data.Probe.Models)
	}
}

func TestServerCreateMonitoringPolicyRejectsMinimumSuccessRate(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)

	body := []byte(`{"name":"Bad policy","scope":"global","min_success_rate":0.8}`)
	policyReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/policies", bytes.NewReader(body))
	policyRec := httptest.NewRecorder()
	server.ServeHTTP(policyRec, policyReq)
	if policyRec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body=%s, want 400", policyRec.Code, policyRec.Body.String())
	}
}

func TestServerCreateMonitoringPolicyRejectsImpossibleSuccessModelCount(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)

	body := []byte(`{"name":"Bad policy","scope":"global","max_models_per_round":1,"min_success_model_count":2}`)
	policyReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/policies", bytes.NewReader(body))
	policyRec := httptest.NewRecorder()
	server.ServeHTTP(policyRec, policyReq)
	if policyRec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body=%s, want 400", policyRec.Code, policyRec.Body.String())
	}
}

func TestServerCreateAccountScopedPolicyRequiresAccountID(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)

	body := []byte(`{"name":"Account policy","scope":"account","check_interval_seconds":300}`)
	policyReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/policies", bytes.NewReader(body))
	policyRec := httptest.NewRecorder()
	server.ServeHTTP(policyRec, policyReq)
	if policyRec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body=%s, want 400", policyRec.Code, policyRec.Body.String())
	}
}

func TestServerResolvesMonitoringPolicyForContext(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)

	globalBody := []byte(`{"name":"Global","scope":"global","probe":{"models":["gpt-4.1-mini"],"timeout_ms":10000},"failure_action":{"type":"priority_down","duration_seconds":60}}`)
	platformBody := []byte(`{"name":"OpenAI","scope":"platform","platform":"openai","probe":{"timeout_ms":8000}}`)
	groupBody := []byte(`{"name":"OpenAI VIP","scope":"group","group_id":20,"failure_action":{"type":"temp_unschedulable","duration_seconds":300}}`)
	accountBody := []byte(`{"name":"Account 100","scope":"account","account_id":100,"recovery_conditions":{"success_threshold":5}}`)
	for _, body := range [][]byte{globalBody, platformBody, groupBody, accountBody} {
		req := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/policies", bytes.NewReader(body))
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create policy status = %d, body=%s", rec.Code, rec.Body.String())
		}
	}

	resolveReq := httptest.NewRequest(http.MethodGet, "/api/sites/"+createResp.Data.ID+"/policies/resolve?platform=openai&group_id=20&account_id=100", nil)
	resolveRec := httptest.NewRecorder()
	server.ServeHTTP(resolveRec, resolveReq)
	if resolveRec.Code != http.StatusOK {
		t.Fatalf("resolve policy status = %d, body=%s", resolveRec.Code, resolveRec.Body.String())
	}
	var resolveResp responseEnvelope[resolvedPolicyResponse]
	decodeResponse(t, resolveRec, &resolveResp)
	if len(resolveResp.Data.MatchedPolicyIDs) != 4 {
		t.Fatalf("matched policy IDs = %+v, want 4 policies", resolveResp.Data.MatchedPolicyIDs)
	}
	if resolveResp.Data.Policy.Probe.TimeoutMS != 8000 || resolveResp.Data.Policy.Probe.Models[0] != "gpt-4.1-mini" {
		t.Fatalf("resolved probe policy = %+v, want inherited models and platform timeout", resolveResp.Data.Policy.Probe)
	}
	if resolveResp.Data.Policy.FailureAction.Type != "temp_unschedulable" || resolveResp.Data.Policy.FailureAction.DurationSeconds != 300 {
		t.Fatalf("resolved failure action = %+v, want group override", resolveResp.Data.Policy.FailureAction)
	}
	if resolveResp.Data.Policy.RecoveryConditions.SuccessThreshold != 5 {
		t.Fatalf("resolved recovery conditions = %+v, want account override", resolveResp.Data.Policy.RecoveryConditions)
	}
}

func TestServerCreatesAlertChannelAndDispatchesEvent(t *testing.T) {
	t.Parallel()

	var received map[string]any
	webhook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("webhook method = %s, want POST", r.Method)
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Fatalf("decode webhook payload: %v", err)
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(webhook.Close)

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)

	channelBody := []byte(`{"name":"Ops Webhook","type":"webhook","endpoint_url":"` + webhook.URL + `"}`)
	channelReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/alert-channels", bytes.NewReader(channelBody))
	channelRec := httptest.NewRecorder()
	server.ServeHTTP(channelRec, channelReq)
	if channelRec.Code != http.StatusCreated {
		t.Fatalf("create alert channel status = %d, body=%s", channelRec.Code, channelRec.Body.String())
	}
	var channelResp responseEnvelope[alertChannelResponse]
	decodeResponse(t, channelRec, &channelResp)
	if channelResp.Data.ID == "" || channelResp.Data.Status != "active" {
		t.Fatalf("unexpected alert channel response: %+v", channelResp.Data)
	}

	if _, err := store.SaveEvent(context.Background(), storage.EventRecord{
		ID:        "event_manual",
		SiteID:    createResp.Data.ID,
		Level:     "warning",
		EventType: "balance_low",
		Title:     "Balance low",
	}); err != nil {
		t.Fatalf("SaveEvent returned error: %v", err)
	}
	dispatchReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/alerts/dispatch", bytes.NewReader([]byte(`{"event_id":"event_manual"}`)))
	dispatchRec := httptest.NewRecorder()
	server.ServeHTTP(dispatchRec, dispatchReq)
	if dispatchRec.Code != http.StatusOK {
		t.Fatalf("dispatch status = %d, body=%s", dispatchRec.Code, dispatchRec.Body.String())
	}
	var dispatchResp responseEnvelope[[]alertDeliveryResponse]
	decodeResponse(t, dispatchRec, &dispatchResp)
	if len(dispatchResp.Data) != 1 || !dispatchResp.Data[0].Success || dispatchResp.Data[0].StatusCode != http.StatusAccepted {
		t.Fatalf("unexpected dispatch response: %+v", dispatchResp.Data)
	}
	deliveriesReq := httptest.NewRequest(http.MethodGet, "/api/sites/"+createResp.Data.ID+"/alert-deliveries", nil)
	deliveriesRec := httptest.NewRecorder()
	server.ServeHTTP(deliveriesRec, deliveriesReq)
	if deliveriesRec.Code != http.StatusOK {
		t.Fatalf("list deliveries status = %d, body=%s", deliveriesRec.Code, deliveriesRec.Body.String())
	}
	var deliveriesResp responseEnvelope[[]alertDeliveryRecordResponse]
	decodeResponse(t, deliveriesRec, &deliveriesResp)
	if len(deliveriesResp.Data) != 1 || deliveriesResp.Data[0].EventID != "event_manual" || deliveriesResp.Data[0].ChannelID != channelResp.Data.ID || !deliveriesResp.Data[0].Success {
		t.Fatalf("unexpected deliveries response: %+v", deliveriesResp.Data)
	}
	eventPayload, ok := received["event"].(map[string]any)
	if !ok || eventPayload["event_type"] != "balance_low" {
		t.Fatalf("received webhook payload = %+v, want balance_low event", received)
	}
}

func TestServerSMTPAlertChannelRedactsPassword(t *testing.T) {
	t.Parallel()

	store, err := storage.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	server := NewServer(Config{Store: store})
	createReq := httptest.NewRequest(http.MethodPost, "/api/sites", bytes.NewReader([]byte(`{"name":"Local","base_url":"http://sub2api.local/","admin_token":"secret","role":"local"}`)))
	createRec := httptest.NewRecorder()
	server.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp responseEnvelope[siteResponse]
	decodeResponse(t, createRec, &createResp)

	channelBody := []byte(`{"name":"Ops Mail","type":"smtp","config":{"host":"smtp.example.com","port":587,"username":"ops","password":"secret","from":"ops@example.com","to":["dev@example.com"]}}`)
	channelReq := httptest.NewRequest(http.MethodPost, "/api/sites/"+createResp.Data.ID+"/alert-channels", bytes.NewReader(channelBody))
	channelRec := httptest.NewRecorder()
	server.ServeHTTP(channelRec, channelReq)
	if channelRec.Code != http.StatusCreated {
		t.Fatalf("create SMTP channel status = %d, body=%s", channelRec.Code, channelRec.Body.String())
	}
	var channelResp responseEnvelope[alertChannelResponse]
	decodeResponse(t, channelRec, &channelResp)
	if channelResp.Data.Config["password"] != nil || channelResp.Data.Config["password_configured"] != true {
		t.Fatalf("SMTP channel response leaked password or missed configured flag: %+v", channelResp.Data.Config)
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/sites/"+createResp.Data.ID+"/alert-channels", nil)
	listRec := httptest.NewRecorder()
	server.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list channel status = %d, body=%s", listRec.Code, listRec.Body.String())
	}
	var listResp responseEnvelope[[]alertChannelResponse]
	decodeResponse(t, listRec, &listResp)
	if listResp.Data[0].Config["password"] != nil || listResp.Data[0].Config["password_configured"] != true {
		t.Fatalf("SMTP list response leaked password or missed configured flag: %+v", listResp.Data[0].Config)
	}
}

type staticSource struct {
	snapshot domain.AssetSnapshot
}

func (s staticSource) FetchAssetSnapshot(context.Context) (domain.AssetSnapshot, error) {
	return s.snapshot, nil
}

type staticSignalSource struct {
	signals map[int64]health.Signals
}

func (s staticSignalSource) FetchPassiveSignals(context.Context, health.PassiveSignalQuery) (map[int64]health.Signals, error) {
	return s.signals, nil
}

type slowSignalSource struct {
	delay time.Duration
}

func (s slowSignalSource) FetchPassiveSignals(ctx context.Context, _ health.PassiveSignalQuery) (map[int64]health.Signals, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(s.delay):
		return map[int64]health.Signals{
			10: {SuccessCount: 10, P95LatencyMS: 100, P95TTFTMS: 50},
		}, nil
	}
}

type recordingPassiveSignalSource struct {
	signals map[int64]health.Signals
	queries []health.PassiveSignalQuery
}

func (s *recordingPassiveSignalSource) FetchPassiveSignals(_ context.Context, query health.PassiveSignalQuery) (map[int64]health.Signals, error) {
	s.queries = append(s.queries, query)
	return s.signals, nil
}

type staticBalanceSource struct {
	sample storage.BalanceSampleRecord
}

func (s staticBalanceSource) FetchBalanceSample(context.Context) (storage.BalanceSampleRecord, error) {
	return s.sample, nil
}

type recordingTarget struct {
	updates     map[int64][]int
	recovered   []int64
	credentials map[int64]map[string]any
	states      map[int64]actuator.SchedulingState
}

func (t *recordingTarget) UpdateAccountPriority(_ context.Context, accountID int64, priority int) error {
	t.updates[accountID] = append(t.updates[accountID], priority)
	return nil
}

func (t *recordingTarget) RecoverAccountState(_ context.Context, accountID int64) error {
	t.recovered = append(t.recovered, accountID)
	return nil
}

func (t *recordingTarget) UpdateAccountCredentials(_ context.Context, accountID int64, credentials map[string]any) error {
	if t.credentials == nil {
		t.credentials = map[int64]map[string]any{}
	}
	t.credentials[accountID] = credentials
	return nil
}

func (t *recordingTarget) UpdateAccountSchedulingState(_ context.Context, accountID int64, state actuator.SchedulingState) error {
	if t.states == nil {
		t.states = map[int64]actuator.SchedulingState{}
	}
	t.states[accountID] = state
	if state.Priority != nil {
		t.updates[accountID] = append(t.updates[accountID], *state.Priority)
	}
	return nil
}

func decodeResponse[T any](t *testing.T, rec *httptest.ResponseRecorder, out *responseEnvelope[T]) {
	t.Helper()
	if err := json.NewDecoder(rec.Body).Decode(out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
}

func writeSub2APIEnvelope(t *testing.T, w http.ResponseWriter, data any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]any{
		"code":    0,
		"message": "success",
		"data":    data,
	}); err != nil {
		t.Fatalf("encode sub2api response: %v", err)
	}
}

func assertDecisionAction(t *testing.T, action storage.DecisionActionRecord, accountID int64, actionType string, targetPriority int) {
	t.Helper()
	if action.AccountID != accountID || action.ActionType != actionType || action.TargetPriority != targetPriority {
		t.Fatalf("action = %+v, want account=%d type=%s priority=%d", action, accountID, actionType, targetPriority)
	}
}

func findDecisionAction(t *testing.T, actions []storage.DecisionActionRecord, accountID int64) storage.DecisionActionRecord {
	t.Helper()
	for _, action := range actions {
		if action.AccountID == accountID {
			return action
		}
	}
	t.Fatalf("action for account %d not found in %+v", accountID, actions)
	return storage.DecisionActionRecord{}
}

func findUpstreamKeyByGroupID(t *testing.T, keys []upstreamKeyResponse, groupID int64) upstreamKeyResponse {
	t.Helper()
	for _, key := range keys {
		if key.GroupID == groupID {
			return key
		}
	}
	t.Fatalf("group ID %d not found in keys: %+v", groupID, keys)
	return upstreamKeyResponse{}
}

func accountHasDeduction(account accountHealthResponse, reason string) bool {
	for _, deduction := range account.Deductions {
		if deduction.Reason == reason && deduction.Points > 0 {
			return true
		}
	}
	return false
}

func snapshotHasDeduction(account storage.AccountHealthSnapshot, reason string) bool {
	for _, deduction := range account.Deductions {
		if deduction.Reason == reason && deduction.Points > 0 {
			return true
		}
	}
	return false
}

func testFloatEqual(left float64, right float64) bool {
	return math.Abs(left-right) < 0.000000001
}
