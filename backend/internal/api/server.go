package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/actuator"
	"github.com/FatBallFish/account_pool_console/backend/internal/alert"
	"github.com/FatBallFish/account_pool_console/backend/internal/collector"
	"github.com/FatBallFish/account_pool_console/backend/internal/control"
	"github.com/FatBallFish/account_pool_console/backend/internal/decision"
	"github.com/FatBallFish/account_pool_console/backend/internal/dispatchscore"
	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/health"
	"github.com/FatBallFish/account_pool_console/backend/internal/inventory"
	"github.com/FatBallFish/account_pool_console/backend/internal/monitor"
	policyresolver "github.com/FatBallFish/account_pool_console/backend/internal/policy"
	"github.com/FatBallFish/account_pool_console/backend/internal/probe"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
	"github.com/FatBallFish/account_pool_console/backend/internal/upstream"
)

type Store interface {
	CreateSite(ctx context.Context, site domain.Site) (domain.Site, error)
	ListSites(ctx context.Context) ([]domain.Site, error)
	GetSite(ctx context.Context, siteID string) (domain.Site, bool, error)
	DeleteSite(ctx context.Context, siteID string) (bool, error)
	SaveLocalSite(ctx context.Context, site domain.LocalSite) (domain.LocalSite, error)
	GetLocalSite(ctx context.Context) (domain.LocalSite, bool, error)
	DeleteLocalSite(ctx context.Context) (bool, error)
	CreateUpstreamSite(ctx context.Context, site domain.UpstreamSite) (domain.UpstreamSite, error)
	UpdateUpstreamSite(ctx context.Context, site domain.UpstreamSite) (domain.UpstreamSite, error)
	GetUpstreamSite(ctx context.Context, siteID string) (domain.UpstreamSite, bool, error)
	ListUpstreamSites(ctx context.Context) ([]domain.UpstreamSite, error)
	DeleteUpstreamSite(ctx context.Context, siteID string) (bool, error)
	SaveUpstreamGroups(ctx context.Context, siteID string, groups []domain.UpstreamGroup) error
	ListUpstreamGroups(ctx context.Context, siteID string) ([]domain.UpstreamGroup, error)
	SaveUpstreamAPIKeys(ctx context.Context, siteID string, keys []domain.UpstreamAPIKey) error
	ListUpstreamAPIKeys(ctx context.Context, siteID string) ([]domain.UpstreamAPIKey, error)
	SaveUpstreamBalanceSnapshot(ctx context.Context, snapshot domain.UpstreamBalanceSnapshot) (domain.UpstreamBalanceSnapshot, error)
	GetLatestUpstreamBalance(ctx context.Context, siteID string) (domain.UpstreamBalanceSnapshot, bool, error)
	SaveInventory(ctx context.Context, siteID string, inventory domain.Inventory) error
	GetLatestInventory(ctx context.Context, siteID string) (storage.InventoryRecord, bool, error)
	SaveProbeRun(ctx context.Context, run storage.ProbeRunRecord) (storage.ProbeRunRecord, error)
	GetLatestProbeRun(ctx context.Context, siteID string, accountID int64) (storage.ProbeRunRecord, bool, error)
	SaveAccountControlState(ctx context.Context, record storage.AccountControlStateRecord) (storage.AccountControlStateRecord, error)
	GetAccountControlState(ctx context.Context, siteID string, accountID int64) (storage.AccountControlStateRecord, bool, error)
	ListAccountControlStates(ctx context.Context, siteID string) ([]storage.AccountControlStateRecord, error)
	SaveDecisionPlan(ctx context.Context, plan storage.DecisionPlanRecord) (storage.DecisionPlanRecord, error)
	GetDecisionPlan(ctx context.Context, planID string) (storage.DecisionPlanRecord, bool, error)
	SaveEvent(ctx context.Context, event storage.EventRecord) (storage.SaveEventResult, error)
	ListEvents(ctx context.Context, siteID string, limit int) ([]storage.EventRecord, error)
	GetEvent(ctx context.Context, eventID string) (storage.EventRecord, bool, error)
	SaveActuatorRun(ctx context.Context, run storage.ActuatorRunRecord) (storage.ActuatorRunRecord, error)
	GetActuatorRun(ctx context.Context, runID string) (storage.ActuatorRunRecord, bool, error)
	GetActuatorRunByKey(ctx context.Context, siteID string, key string) (storage.ActuatorRunRecord, bool, error)
	ListActuatorRuns(ctx context.Context, siteID string, limit int) ([]storage.ActuatorRunRecord, error)
	SaveRestoreSchedule(ctx context.Context, schedule storage.RestoreScheduleRecord) (storage.RestoreScheduleRecord, error)
	ListDueRestoreSchedules(ctx context.Context, siteID string, now time.Time, limit int) ([]storage.RestoreScheduleRecord, error)
	MarkRestoreScheduleStatus(ctx context.Context, scheduleID string, status string, message string) error
	SaveUpstreamKey(ctx context.Context, key storage.UpstreamKeyRecord) (storage.UpstreamKeyRecord, error)
	GetUpstreamKey(ctx context.Context, keyID string) (storage.UpstreamKeyRecord, bool, error)
	ListUpstreamKeys(ctx context.Context, siteID string) ([]storage.UpstreamKeyRecord, error)
	SaveUpstreamKeyAccountLink(ctx context.Context, link storage.UpstreamKeyAccountLinkRecord) (storage.UpstreamKeyAccountLinkRecord, error)
	ListUpstreamKeyAccountLinks(ctx context.Context, siteID string, upstreamKeyID string) ([]storage.UpstreamKeyAccountLinkRecord, error)
	SaveCostSnapshot(ctx context.Context, snapshot storage.CostSnapshotRecord) (storage.CostSnapshotRecord, error)
	ListCostSnapshots(ctx context.Context, upstreamKeyID string) ([]storage.CostSnapshotRecord, error)
	SaveBalanceSample(ctx context.Context, sample storage.BalanceSampleRecord) (storage.BalanceSampleRecord, error)
	GetLatestBalanceSample(ctx context.Context, siteID string) (storage.BalanceSampleRecord, bool, error)
	SaveMonitoringPolicy(ctx context.Context, policy storage.MonitoringPolicyRecord) (storage.MonitoringPolicyRecord, error)
	ListMonitoringPolicies(ctx context.Context, siteID string) ([]storage.MonitoringPolicyRecord, error)
	SaveSchedulerSettings(ctx context.Context, settings storage.SchedulerSettings) error
	GetSchedulerSettings(ctx context.Context) (storage.SchedulerSettings, error)
	SaveOverviewSnapshot(ctx context.Context, record storage.OverviewSnapshotRecord) error
	GetLatestOverviewSnapshot(ctx context.Context, siteID string) (storage.OverviewSnapshotRecord, bool, error)
	SaveAccountHealthSnapshot(ctx context.Context, record storage.AccountHealthSnapshotRecord) error
	GetLatestAccountHealthSnapshot(ctx context.Context, siteID string) (storage.AccountHealthSnapshotRecord, bool, error)
	SaveGroupHealthSnapshot(ctx context.Context, record storage.GroupHealthSnapshotRecord) error
	GetLatestGroupHealthSnapshot(ctx context.Context, siteID string) (storage.GroupHealthSnapshotRecord, bool, error)
	SaveAlertChannel(ctx context.Context, channel storage.AlertChannelRecord) (storage.AlertChannelRecord, error)
	ListAlertChannels(ctx context.Context, siteID string) ([]storage.AlertChannelRecord, error)
	SaveAlertDelivery(ctx context.Context, delivery storage.AlertDeliveryRecord) (storage.AlertDeliveryRecord, error)
	ListAlertDeliveries(ctx context.Context, siteID string, limit int) ([]storage.AlertDeliveryRecord, error)
}

type InventorySource interface {
	FetchAssetSnapshot(ctx context.Context) (domain.AssetSnapshot, error)
}

type PassiveSignalSource interface {
	FetchPassiveSignals(ctx context.Context, query health.PassiveSignalQuery) (map[int64]health.Signals, error)
}

type BalanceSource interface {
	FetchBalanceSample(ctx context.Context) (storage.BalanceSampleRecord, error)
}

type UpstreamSyncService interface {
	SyncSite(ctx context.Context, siteID string) (upstream.SyncResult, error)
}

type SecretSealer interface {
	Seal(plaintext string) (string, error)
	Open(value string) (string, error)
}

type SourceFactory func(site domain.Site) InventorySource
type SignalSourceFactory func(site domain.Site) PassiveSignalSource
type ActuatorTargetFactory func(site domain.Site) actuator.Target
type BalanceSourceFactory func(site domain.Site) BalanceSource

type Config struct {
	Store                 Store
	AdminPassword         string
	SecretSealer          SecretSealer
	SourceFactory         SourceFactory
	SignalSourceFactory   SignalSourceFactory
	HealthSignalTimeout   time.Duration
	ActuatorTargetFactory ActuatorTargetFactory
	BalanceSourceFactory  BalanceSourceFactory
	UpstreamUserClient    *upstream.UserClient
	UpstreamSyncService   UpstreamSyncService
}

type Server struct {
	store                 Store
	adminPassword         string
	secretSealer          SecretSealer
	sourceFactory         SourceFactory
	signalSourceFactory   SignalSourceFactory
	healthSignalTimeout   time.Duration
	actuatorTargetFactory ActuatorTargetFactory
	balanceSourceFactory  BalanceSourceFactory
	upstreamUserClient    *upstream.UserClient
	upstreamSyncService   UpstreamSyncService
	mux                   *http.ServeMux
}

type responseEnvelope[T any] struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    T      `json:"data"`
}

type siteResponse struct {
	ID                   string  `json:"id"`
	Name                 string  `json:"name"`
	BaseURL              string  `json:"base_url"`
	AdminToken           string  `json:"admin_token,omitempty"`
	AdminTokenConfigured bool    `json:"admin_token_configured"`
	Role                 string  `json:"role"`
	Status               string  `json:"status"`
	LastSyncAt           *string `json:"last_sync_at,omitempty"`
}

type localSiteResponse struct {
	ID                   string  `json:"id"`
	Name                 string  `json:"name"`
	BaseURL              string  `json:"base_url"`
	AdminToken           string  `json:"admin_token,omitempty"`
	AdminTokenConfigured bool    `json:"admin_token_configured"`
	Status               string  `json:"status"`
	LastSyncAt           *string `json:"last_sync_at,omitempty"`
	LastSyncStatus       string  `json:"last_sync_status,omitempty"`
	LastSyncError        string  `json:"last_sync_error,omitempty"`
}

type upstreamSiteResponse struct {
	ID                     string  `json:"id"`
	Name                   string  `json:"name"`
	BaseURL                string  `json:"base_url"`
	Username               string  `json:"username"`
	Password               string  `json:"password,omitempty"`
	PasswordConfigured     bool    `json:"password_configured"`
	TokenConfigured        bool    `json:"token_configured"`
	RechargeRatioCNYPerUSD float64 `json:"recharge_ratio_cny_per_usd"`
	RechargeRatioSource    string  `json:"recharge_ratio_source"`
	SyncEnabled            bool    `json:"sync_enabled"`
	SyncIntervalSeconds    int     `json:"sync_interval_seconds"`
	BalanceLowThreshold    float64 `json:"balance_low_threshold,omitempty"`
	ETALowThresholdHours   float64 `json:"eta_low_threshold_hours,omitempty"`
	NotifyGroupChanges     bool    `json:"notify_group_changes"`
	NotifyKeyChanges       bool    `json:"notify_key_changes"`
	Status                 string  `json:"status"`
	LastLoginAt            *string `json:"last_login_at,omitempty"`
	LastSyncAt             *string `json:"last_sync_at,omitempty"`
	NextSyncAt             *string `json:"next_sync_at,omitempty"`
	LastSyncStatus         string  `json:"last_sync_status,omitempty"`
	LastSyncError          string  `json:"last_sync_error,omitempty"`
	GroupCount             int     `json:"group_count"`
	APIKeyCount            int     `json:"api_key_count"`
}

type upstreamSiteRequest struct {
	Name                    string   `json:"name"`
	BaseURL                 string   `json:"base_url"`
	Username                string   `json:"username"`
	Password                string   `json:"password"`
	RechargeRatioCNYPerUSD  float64  `json:"recharge_ratio_cny_per_usd"`
	SyncEnabled             *bool    `json:"sync_enabled"`
	SyncIntervalSeconds     int      `json:"sync_interval_seconds"`
	BalanceLowThreshold     float64  `json:"balance_low_threshold"`
	ETALowThresholdHours    float64  `json:"eta_low_threshold_hours"`
	NotifyGroupChanges      *bool    `json:"notify_group_changes"`
	NotifyKeyChanges        *bool    `json:"notify_key_changes"`
	AccessToken             string   `json:"access_token"`
	RefreshToken            string   `json:"refresh_token"`
	TokenExpiresAt          *string  `json:"token_expires_at"`
	ConsecutiveSyncFailures int      `json:"consecutive_sync_failures"`
	Status                  string   `json:"status"`
	LastLoginAt             *string  `json:"last_login_at"`
	LastSyncAt              *string  `json:"last_sync_at"`
	NextSyncAt              *string  `json:"next_sync_at"`
	LastSyncStatus          string   `json:"last_sync_status"`
	LastSyncError           string   `json:"last_sync_error"`
	_                       struct{} `json:"-"`
}

type siteConnectionTestResponse struct {
	SiteID               string `json:"site_id"`
	Success              bool   `json:"success"`
	Message              string `json:"message"`
	AccountCount         int    `json:"account_count"`
	GroupCount           int    `json:"group_count"`
	AdminTokenConfigured bool   `json:"admin_token_configured"`
	CheckedAt            string `json:"checked_at"`
}

type inventoryResponse struct {
	SiteID    string           `json:"site_id"`
	SyncedAt  string           `json:"synced_at"`
	Inventory domain.Inventory `json:"inventory"`
}

type accountHealthResponse struct {
	AccountID   int64                   `json:"account_id"`
	Name        string                  `json:"name"`
	Platform    string                  `json:"platform"`
	Score       float64                 `json:"score"`
	HealthState string                  `json:"health_state"`
	Source      string                  `json:"source"`
	NeedsProbe  bool                    `json:"needs_probe"`
	ProbeReason string                  `json:"probe_reason,omitempty"`
	Deductions  []health.ScoreDeduction `json:"deductions,omitempty"`
	LastProbe   *probeResponse          `json:"last_probe,omitempty"`
}

type accountControlResponse struct {
	AccountID            int64    `json:"account_id"`
	AccountName          string   `json:"account_name"`
	Platform             string   `json:"platform"`
	GroupNames           []string `json:"group_names,omitempty"`
	Priority             int      `json:"priority"`
	RateMultiplier       float64  `json:"rate_multiplier"`
	MonitorEnabled       bool     `json:"monitor_enabled"`
	Managed              bool     `json:"managed"`
	ManualPaused         bool     `json:"manual_paused"`
	ControlState         string   `json:"control_state"`
	PolicyID             string   `json:"policy_id,omitempty"`
	ConsecutiveFailures  int      `json:"consecutive_failures"`
	ConsecutiveSuccesses int      `json:"consecutive_successes"`
	LastProbeAt          string   `json:"last_probe_at,omitempty"`
	LastProbeStatus      string   `json:"last_probe_status,omitempty"`
}

type controlDashboardResponse struct {
	TotalAccounts             int                      `json:"total_accounts"`
	MonitorEnabledAccounts    int                      `json:"monitor_enabled_accounts"`
	ManagedAccounts           int                      `json:"managed_accounts"`
	HealthyAccounts           int                      `json:"healthy_accounts"`
	DegradedAccounts          int                      `json:"degraded_accounts"`
	TempUnschedulableAccounts int                      `json:"temp_unschedulable_accounts"`
	DisabledByPoolAccounts    int                      `json:"disabled_by_pool_accounts"`
	RecoveringAccounts        int                      `json:"recovering_accounts"`
	UnmanagedAccounts         int                      `json:"unmanaged_accounts"`
	RecentEvents              []eventResponse          `json:"recent_events"`
	ProblemAccounts           []accountControlResponse `json:"problem_accounts"`
}

type probeResponse struct {
	AccountID  int64  `json:"account_id,omitempty"`
	Model      string `json:"model"`
	Status     string `json:"status"`
	StatusCode int    `json:"status_code"`
	Message    string `json:"message"`
	LatencyMS  int    `json:"latency_ms"`
	TTFTMS     int    `json:"ttft_ms"`
	CheckedAt  string `json:"checked_at"`
}

type healthResponse struct {
	SiteID        string                            `json:"site_id"`
	SyncedAt      string                            `json:"synced_at"`
	Accounts      []accountHealthResponse           `json:"accounts"`
	AccountGroups []domain.AccountGroupHealth       `json:"account_groups"`
	Platforms     map[string]domain.PlatformSummary `json:"platforms"`
}

type decisionResponse = storage.DecisionPlanRecord
type eventResponse = storage.EventRecord
type applyResponse = storage.ActuatorRunRecord
type upstreamKeyResponse = storage.UpstreamKeyRecord
type upstreamKeyAccountLinkResponse = storage.UpstreamKeyAccountLinkRecord
type upstreamKeyRevealResponse struct {
	KeyID        string `json:"key_id"`
	KeyPlaintext string `json:"key_plaintext"`
}
type upstreamKeySyncResponse struct {
	KeyID       string   `json:"key_id"`
	SyncedCount int      `json:"synced_count"`
	FailedCount int      `json:"failed_count"`
	Errors      []string `json:"errors,omitempty"`
}
type balanceSampleResponse = storage.BalanceSampleRecord
type policyResponse = storage.MonitoringPolicyRecord
type alertChannelResponse = storage.AlertChannelRecord
type alertDeliveryResponse = alert.DeliveryResult
type alertDeliveryRecordResponse = storage.AlertDeliveryRecord
type monitorRunResponse = monitor.RunSummary
type batchProbeResponse struct {
	SiteID       string          `json:"site_id"`
	Platform     string          `json:"platform,omitempty"`
	ProbedCount  int             `json:"probed_count"`
	SkippedCount int             `json:"skipped_count"`
	FailedCount  int             `json:"failed_count"`
	Results      []probeResponse `json:"results"`
	Skipped      []string        `json:"skipped,omitempty"`
}

type resolvedPolicyResponse struct {
	Policy           storage.MonitoringPolicyRecord `json:"policy"`
	MatchedPolicyIDs []string                       `json:"matched_policy_ids"`
}

func NewServer(cfg Config) *Server {
	healthSignalTimeout := cfg.HealthSignalTimeout
	if healthSignalTimeout <= 0 {
		healthSignalTimeout = 1500 * time.Millisecond
	}
	s := &Server{
		store:                 cfg.Store,
		adminPassword:         strings.TrimSpace(cfg.AdminPassword),
		secretSealer:          cfg.SecretSealer,
		sourceFactory:         cfg.SourceFactory,
		signalSourceFactory:   cfg.SignalSourceFactory,
		healthSignalTimeout:   healthSignalTimeout,
		actuatorTargetFactory: cfg.ActuatorTargetFactory,
		balanceSourceFactory:  cfg.BalanceSourceFactory,
		upstreamUserClient:    cfg.UpstreamUserClient,
		upstreamSyncService:   cfg.UpstreamSyncService,
		mux:                   http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	applyCORSHeaders(w, r)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if s.adminPassword != "" && !s.authorized(r) {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) authorized(r *http.Request) bool {
	if strings.TrimSpace(r.Header.Get("X-Admin-Password")) == s.adminPassword {
		return true
	}
	if r.URL.Path == "/api/stream" {
		return strings.TrimSpace(r.URL.Query().Get("admin_password")) == s.adminPassword
	}
	return false
}

func (s *Server) routes() {
	s.mux.HandleFunc("/api/stream", s.handleStream)
	s.mux.HandleFunc("/api/settings/scheduler", s.handleSchedulerSettings)
	s.mux.HandleFunc("/api/local-site", s.handleLocalSite)
	s.mux.HandleFunc("/api/local-site/", s.handleLocalSiteAction)
	s.mux.HandleFunc("/api/upstream-sites", s.handleUpstreamSites)
	s.mux.HandleFunc("/api/upstream-sites/test-login", s.testUnsavedUpstreamLogin)
	s.mux.HandleFunc("/api/upstream-sites/", s.handleUpstreamSiteAction)
	s.mux.HandleFunc("/api/sites", s.handleSites)
	s.mux.HandleFunc("/api/sites/", s.handleSiteAction)
}

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming is not supported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	writeSnapshotTick(w, flusher)
	if r.URL.Query().Get("once") == "1" {
		return
	}
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			writeSnapshotTick(w, flusher)
		}
	}
}

func writeSnapshotTick(w io.Writer, flusher http.Flusher) {
	payload, _ := json.Marshal(map[string]string{
		"type":        "snapshot_tick",
		"server_time": time.Now().Format(time.RFC3339),
	})
	_, _ = fmt.Fprintf(w, "event: snapshot_tick\ndata: %s\n\n", payload)
	flusher.Flush()
}

func (s *Server) handleSchedulerSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		settings, err := s.store.GetSchedulerSettings(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, responseEnvelope[storage.SchedulerSettings]{Code: 0, Message: "success", Data: settings})
	case http.MethodPut:
		var req storage.SchedulerSettings
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid json")
			return
		}
		if err := s.store.SaveSchedulerSettings(r.Context(), req); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		settings, err := s.store.GetSchedulerSettings(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, responseEnvelope[storage.SchedulerSettings]{Code: 0, Message: "success", Data: settings})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleLocalSite(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		site, ok, err := s.store.GetLocalSite(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if !ok {
			writeJSON(w, http.StatusOK, responseEnvelope[*localSiteResponse]{Code: 0, Message: "success", Data: nil})
			return
		}
		out := localSiteToResponse(site)
		writeJSON(w, http.StatusOK, responseEnvelope[localSiteResponse]{Code: 0, Message: "success", Data: out})
	case http.MethodPut:
		var req struct {
			Name       string `json:"name"`
			BaseURL    string `json:"base_url"`
			AdminToken string `json:"admin_token"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid json")
			return
		}
		existing, hasExisting, err := s.store.GetLocalSite(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if strings.TrimSpace(req.AdminToken) == "" && hasExisting {
			req.AdminToken = existing.AdminToken
		}
		site, err := domain.NewLocalSite(domain.LocalSiteInput{Name: req.Name, BaseURL: req.BaseURL, AdminToken: req.AdminToken})
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if hasExisting {
			site.CreatedAt = existing.CreatedAt
			site.LastSyncAt = existing.LastSyncAt
		}
		saved, err := s.store.SaveLocalSite(r.Context(), site)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.collectLocalSiteAfterSave()
		writeJSON(w, http.StatusOK, responseEnvelope[localSiteResponse]{Code: 0, Message: "success", Data: localSiteToResponse(saved)})
	case http.MethodDelete:
		deleted, err := s.store.DeleteLocalSite(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, responseEnvelope[map[string]any]{Code: 0, Message: "success", Data: map[string]any{"deleted": deleted}})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleLocalSiteAction(w http.ResponseWriter, r *http.Request) {
	action := strings.TrimPrefix(r.URL.Path, "/api/local-site/")
	if r.Method == http.MethodPost && action == "test-connection" {
		site, ok, err := s.resolveLocalSiteForConnectionTest(r)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if !ok {
			writeError(w, http.StatusNotFound, "local site not configured")
			return
		}
		s.testResolvedSiteConnection(w, r, site)
		return
	}
	site, ok, err := s.store.GetLocalSite(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "local site not configured")
		return
	}
	switch {
	case r.Method == http.MethodPost && action == "sync":
		s.syncSite(w, r, site.ID)
	case r.Method == http.MethodGet && action == "overview":
		s.getLocalOverviewSnapshot(w, r, site.ID)
	case r.Method == http.MethodGet && action == "accounts":
		s.getLocalAccountSnapshot(w, r, site.ID)
	case r.Method == http.MethodGet && action == "groups":
		s.getLocalGroupSnapshot(w, r, site.ID)
	case r.Method == http.MethodGet && action == "inventory":
		s.getInventory(w, r, site.ID)
	case r.Method == http.MethodGet && action == "health":
		s.getHealth(w, r, site.ID)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) collectLocalSiteAfterSave() {
	if s.sourceFactory == nil {
		return
	}
	go func() {
		collectCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		localCollector := &collector.LocalCollector{
			Store: s.store,
			InventorySourceFactory: func(site domain.Site) collector.InventorySource {
				return s.sourceFactory(site)
			},
			PassiveSignalSourceFactory: func(site domain.Site) collector.PassiveSignalSource {
				if s.signalSourceFactory == nil {
					return nil
				}
				return s.signalSourceFactory(site)
			},
		}
		_, _ = localCollector.Collect(collectCtx)
	}()
}

func (s *Server) getLocalOverviewSnapshot(w http.ResponseWriter, r *http.Request, siteID string) {
	record, ok, err := s.store.GetLatestOverviewSnapshot(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		record = storage.OverviewSnapshotRecord{SiteID: siteID}
	}
	writeJSON(w, http.StatusOK, responseEnvelope[storage.OverviewSnapshotRecord]{Code: 0, Message: "success", Data: record})
}

func (s *Server) getLocalAccountSnapshot(w http.ResponseWriter, r *http.Request, siteID string) {
	record, ok, err := s.store.GetLatestAccountHealthSnapshot(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		record = storage.AccountHealthSnapshotRecord{SiteID: siteID, Accounts: []storage.AccountHealthSnapshot{}}
	}
	writeJSON(w, http.StatusOK, responseEnvelope[storage.AccountHealthSnapshotRecord]{Code: 0, Message: "success", Data: record})
}

func (s *Server) getLocalGroupSnapshot(w http.ResponseWriter, r *http.Request, siteID string) {
	record, ok, err := s.store.GetLatestGroupHealthSnapshot(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		record = storage.GroupHealthSnapshotRecord{SiteID: siteID, Groups: []storage.GroupHealthSnapshot{}}
	}
	writeJSON(w, http.StatusOK, responseEnvelope[storage.GroupHealthSnapshotRecord]{Code: 0, Message: "success", Data: record})
}

func (s *Server) handleUpstreamSites(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		sites, err := s.store.ListUpstreamSites(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		out := make([]upstreamSiteResponse, 0, len(sites))
		for _, site := range sites {
			out = append(out, s.upstreamSiteToResponse(r.Context(), site))
		}
		writeJSON(w, http.StatusOK, responseEnvelope[[]upstreamSiteResponse]{Code: 0, Message: "success", Data: out})
	case http.MethodPost:
		site, err := s.readUpstreamSite(r)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		site, err = s.upstreamClient().EnsureToken(r.Context(), site)
		if err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		saved, err := s.store.CreateUpstreamSite(r.Context(), site)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, responseEnvelope[upstreamSiteResponse]{Code: 0, Message: "success", Data: s.upstreamSiteToResponse(r.Context(), saved)})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleUpstreamSiteAction(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.TrimPrefix(r.URL.Path, "/api/upstream-sites/")
	parts := strings.Split(strings.Trim(trimmed, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	siteID := parts[0]
	action := strings.Join(parts[1:], "/")
	switch {
	case r.Method == http.MethodPut && action == "":
		existing, ok, err := s.store.GetUpstreamSite(r.Context(), siteID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if !ok {
			writeError(w, http.StatusNotFound, "upstream site not found")
			return
		}
		site, credentialsChanged, err := s.readUpstreamSiteUpdate(r, existing)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if credentialsChanged {
			site, err = s.upstreamClient().EnsureToken(r.Context(), site)
			if err != nil {
				writeError(w, http.StatusBadGateway, err.Error())
				return
			}
		}
		saved, err := s.store.UpdateUpstreamSite(r.Context(), site)
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, responseEnvelope[upstreamSiteResponse]{Code: 0, Message: "success", Data: s.upstreamSiteToResponse(r.Context(), saved)})
	case r.Method == http.MethodDelete && action == "":
		deleted, err := s.store.DeleteUpstreamSite(r.Context(), siteID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if !deleted {
			writeError(w, http.StatusNotFound, "upstream site not found")
			return
		}
		writeJSON(w, http.StatusOK, responseEnvelope[map[string]any]{Code: 0, Message: "success", Data: map[string]any{"deleted": true}})
	case r.Method == http.MethodGet && action == "groups":
		groups, err := s.store.ListUpstreamGroups(r.Context(), siteID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, responseEnvelope[[]domain.UpstreamGroup]{Code: 0, Message: "success", Data: groups})
	case r.Method == http.MethodGet && action == "api-keys":
		keys, err := s.store.ListUpstreamAPIKeys(r.Context(), siteID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, responseEnvelope[[]domain.UpstreamAPIKey]{Code: 0, Message: "success", Data: keys})
	case r.Method == http.MethodGet && action == "balance":
		balance, ok, err := s.store.GetLatestUpstreamBalance(r.Context(), siteID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if !ok {
			writeJSON(w, http.StatusOK, responseEnvelope[*domain.UpstreamBalanceSnapshot]{Code: 0, Message: "success", Data: nil})
			return
		}
		writeJSON(w, http.StatusOK, responseEnvelope[domain.UpstreamBalanceSnapshot]{Code: 0, Message: "success", Data: balance})
	case r.Method == http.MethodPost && action == "test-login":
		s.testUpstreamLogin(w, r, siteID)
	case r.Method == http.MethodPost && action == "sync":
		s.syncUpstreamSite(w, r, siteID)
	case r.Method == http.MethodPost && action == "api-keys":
		s.createUpstreamAPIKey(w, r, siteID)
	case r.Method == http.MethodPut && strings.HasPrefix(action, "api-keys/") && strings.HasSuffix(action, "/group"):
		keyID := strings.TrimSuffix(strings.TrimPrefix(action, "api-keys/"), "/group")
		s.updateUpstreamAPIKeyGroup(w, r, siteID, keyID)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) testUpstreamLogin(w http.ResponseWriter, r *http.Request, siteID string) {
	client := s.upstreamClient()
	site, ok, err := s.store.GetUpstreamSite(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "upstream site not found")
		return
	}
	updated, err := client.EnsureToken(r.Context(), site)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if _, err := s.store.UpdateUpstreamSite(r.Context(), updated); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[map[string]any]{
		Code:    0,
		Message: "success",
		Data: map[string]any{
			"success":          true,
			"token_configured": strings.TrimSpace(updated.AccessToken) != "",
			"checked_at":       time.Now().Format(time.RFC3339),
		},
	})
}

func (s *Server) testUnsavedUpstreamLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	site, err := s.readUpstreamSite(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, err := s.upstreamClient().EnsureToken(r.Context(), site)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[map[string]any]{
		Code:    0,
		Message: "success",
		Data: map[string]any{
			"success":          true,
			"token_configured": strings.TrimSpace(updated.AccessToken) != "",
			"checked_at":       time.Now().Format(time.RFC3339),
		},
	})
}

func (s *Server) syncUpstreamSite(w http.ResponseWriter, r *http.Request, siteID string) {
	service := s.upstreamSync()
	result, err := service.SyncSite(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[upstream.SyncResult]{Code: 0, Message: "success", Data: result})
}

func (s *Server) createUpstreamAPIKey(w http.ResponseWriter, r *http.Request, siteID string) {
	var req map[string]any
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	site, ok, err := s.store.GetUpstreamSite(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "upstream site not found")
		return
	}
	key, updated, err := s.upstreamClient().CreateAPIKey(r.Context(), site, req)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	_, _ = s.store.UpdateUpstreamSite(r.Context(), updated)
	_, _ = s.upstreamSync().SyncSite(r.Context(), siteID)
	writeJSON(w, http.StatusCreated, responseEnvelope[upstream.UserAPIKey]{Code: 0, Message: "success", Data: key})
}

func (s *Server) updateUpstreamAPIKeyGroup(w http.ResponseWriter, r *http.Request, siteID string, keyID string) {
	var req struct {
		GroupID int64 `json:"group_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(keyID) == "" || req.GroupID <= 0 {
		writeError(w, http.StatusBadRequest, "key_id and group_id are required")
		return
	}
	site, ok, err := s.store.GetUpstreamSite(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "upstream site not found")
		return
	}
	key, updated, err := s.upstreamClient().UpdateAPIKeyGroup(r.Context(), site, keyID, req.GroupID)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	_, _ = s.store.UpdateUpstreamSite(r.Context(), updated)
	_, _ = s.upstreamSync().SyncSite(r.Context(), siteID)
	writeJSON(w, http.StatusOK, responseEnvelope[upstream.UserAPIKey]{Code: 0, Message: "success", Data: key})
}

func (s *Server) upstreamClient() *upstream.UserClient {
	if s.upstreamUserClient != nil {
		return s.upstreamUserClient
	}
	return upstream.NewUserClient(upstream.UserClientConfig{})
}

func (s *Server) upstreamSync() UpstreamSyncService {
	if s.upstreamSyncService != nil {
		return s.upstreamSyncService
	}
	return upstream.NewSyncService(upstream.SyncConfig{Store: s.store, UserClient: s.upstreamClient()})
}

func (s *Server) resolveLocalSiteForConnectionTest(r *http.Request) (domain.Site, bool, error) {
	if r.Body != nil {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			return domain.Site{}, false, err
		}
		if len(bytesTrimSpace(raw)) > 0 && string(bytesTrimSpace(raw)) != "{}" {
			var req struct {
				Name       string `json:"name"`
				BaseURL    string `json:"base_url"`
				AdminToken string `json:"admin_token"`
			}
			if err := json.Unmarshal(raw, &req); err != nil {
				return domain.Site{}, false, fmt.Errorf("invalid json")
			}
			site, err := domain.NewSite(domain.CreateSiteInput{
				Name:       req.Name,
				BaseURL:    req.BaseURL,
				AdminToken: req.AdminToken,
				Role:       domain.SiteRoleLocal,
			})
			if err != nil {
				return domain.Site{}, false, err
			}
			site.ID = "local"
			return site, true, nil
		}
	}
	local, ok, err := s.store.GetLocalSite(r.Context())
	if err != nil || !ok {
		return domain.Site{}, ok, err
	}
	return domain.Site{
		ID:         local.ID,
		Name:       local.Name,
		BaseURL:    local.BaseURL,
		AdminToken: local.AdminToken,
		Role:       domain.SiteRoleLocal,
		Status:     local.Status,
		LastSyncAt: local.LastSyncAt,
		CreatedAt:  local.CreatedAt,
		UpdatedAt:  local.UpdatedAt,
	}, true, nil
}

func bytesTrimSpace(value []byte) []byte {
	return []byte(strings.TrimSpace(string(value)))
}

func localSiteToResponse(site domain.LocalSite) localSiteResponse {
	return localSiteResponse{
		ID:                   site.ID,
		Name:                 site.Name,
		BaseURL:              site.BaseURL,
		AdminTokenConfigured: strings.TrimSpace(site.AdminToken) != "" || site.AdminTokenConfigured,
		Status:               site.Status,
		LastSyncAt:           formatTimePtr(site.LastSyncAt),
		LastSyncStatus:       site.LastSyncStatus,
		LastSyncError:        site.LastSyncError,
	}
}

func (s *Server) upstreamSiteToResponse(ctx context.Context, site domain.UpstreamSite) upstreamSiteResponse {
	groups, _ := s.store.ListUpstreamGroups(ctx, site.ID)
	keys, _ := s.store.ListUpstreamAPIKeys(ctx, site.ID)
	return upstreamSiteResponse{
		ID:                     site.ID,
		Name:                   site.Name,
		BaseURL:                site.BaseURL,
		Username:               site.Username,
		PasswordConfigured:     strings.TrimSpace(site.Password) != "" || site.PasswordConfigured,
		TokenConfigured:        strings.TrimSpace(site.AccessToken) != "" || strings.TrimSpace(site.RefreshToken) != "",
		RechargeRatioCNYPerUSD: site.RechargeRatioCNYPerUSD,
		RechargeRatioSource:    site.RechargeRatioSource,
		SyncEnabled:            site.SyncEnabled,
		SyncIntervalSeconds:    site.SyncIntervalSeconds,
		BalanceLowThreshold:    site.BalanceLowThreshold,
		ETALowThresholdHours:   site.ETALowThresholdHours,
		NotifyGroupChanges:     site.NotifyGroupChanges,
		NotifyKeyChanges:       site.NotifyKeyChanges,
		Status:                 site.Status,
		LastLoginAt:            formatTimePtr(site.LastLoginAt),
		LastSyncAt:             formatTimePtr(site.LastSyncAt),
		NextSyncAt:             formatTimePtr(site.NextSyncAt),
		LastSyncStatus:         site.LastSyncStatus,
		LastSyncError:          site.LastSyncError,
		GroupCount:             len(groups),
		APIKeyCount:            len(keys),
	}
}

func (s *Server) readUpstreamSite(r *http.Request) (domain.UpstreamSite, error) {
	req, err := decodeUpstreamSiteRequest(r)
	if err != nil {
		return domain.UpstreamSite{}, err
	}
	return upstreamSiteFromRequest(req)
}

func (s *Server) readUpstreamSiteUpdate(r *http.Request, existing domain.UpstreamSite) (domain.UpstreamSite, bool, error) {
	req, err := decodeUpstreamSiteRequest(r)
	if err != nil {
		return domain.UpstreamSite{}, false, err
	}
	if strings.TrimSpace(req.Password) == "" {
		req.Password = existing.Password
	}
	site, err := upstreamSiteFromRequest(req)
	if err != nil {
		return domain.UpstreamSite{}, false, err
	}
	credentialsChanged := strings.TrimRight(strings.TrimSpace(req.BaseURL), "/") != existing.BaseURL ||
		strings.TrimSpace(req.Username) != existing.Username ||
		(strings.TrimSpace(req.Password) != "" && strings.TrimSpace(req.Password) != existing.Password)
	site.ID = existing.ID
	site.CreatedAt = existing.CreatedAt
	if credentialsChanged {
		site.AccessToken = ""
		site.RefreshToken = ""
		site.TokenExpiresAt = nil
		site.LastLoginAt = nil
	} else {
		site.AccessToken = existing.AccessToken
		site.RefreshToken = existing.RefreshToken
		site.TokenExpiresAt = existing.TokenExpiresAt
		site.LastLoginAt = existing.LastLoginAt
	}
	site.LastSyncAt = existing.LastSyncAt
	site.NextSyncAt = existing.NextSyncAt
	site.LastSyncStatus = existing.LastSyncStatus
	site.LastSyncError = existing.LastSyncError
	site.ConsecutiveSyncFailures = existing.ConsecutiveSyncFailures
	if strings.TrimSpace(req.Status) != "" {
		site.Status = strings.TrimSpace(req.Status)
	}
	return site, credentialsChanged, nil
}

func decodeUpstreamSiteRequest(r *http.Request) (upstreamSiteRequest, error) {
	var req upstreamSiteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return upstreamSiteRequest{}, fmt.Errorf("invalid json")
	}
	return req, nil
}

func upstreamSiteFromRequest(req upstreamSiteRequest) (domain.UpstreamSite, error) {
	site, err := domain.NewUpstreamSite(domain.UpstreamSiteInput{
		Name:                 req.Name,
		BaseURL:              req.BaseURL,
		Username:             req.Username,
		Password:             req.Password,
		ManualRatio:          req.RechargeRatioCNYPerUSD,
		SyncEnabled:          req.SyncEnabled,
		SyncIntervalSeconds:  req.SyncIntervalSeconds,
		BalanceLowThreshold:  req.BalanceLowThreshold,
		ETALowThresholdHours: req.ETALowThresholdHours,
		NotifyGroupChanges:   req.NotifyGroupChanges,
		NotifyKeyChanges:     req.NotifyKeyChanges,
	})
	if err != nil {
		return domain.UpstreamSite{}, err
	}
	site.AccessToken = strings.TrimSpace(req.AccessToken)
	site.RefreshToken = strings.TrimSpace(req.RefreshToken)
	site.TokenExpiresAt = parseOptionalTime(req.TokenExpiresAt)
	site.LastLoginAt = parseOptionalTime(req.LastLoginAt)
	site.LastSyncAt = parseOptionalTime(req.LastSyncAt)
	site.NextSyncAt = parseOptionalTime(req.NextSyncAt)
	site.LastSyncStatus = strings.TrimSpace(req.LastSyncStatus)
	site.LastSyncError = strings.TrimSpace(req.LastSyncError)
	site.ConsecutiveSyncFailures = req.ConsecutiveSyncFailures
	if strings.TrimSpace(req.Status) != "" {
		site.Status = strings.TrimSpace(req.Status)
	}
	return site, nil
}

func (s *Server) handleSites(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		s.createSite(w, r)
	case http.MethodGet:
		s.listSites(w, r)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) createSite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name       string `json:"name"`
		BaseURL    string `json:"base_url"`
		AdminToken string `json:"admin_token"`
		Role       string `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	site, err := domain.NewSite(domain.CreateSiteInput{
		Name:       req.Name,
		BaseURL:    req.BaseURL,
		AdminToken: req.AdminToken,
		Role:       req.Role,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := s.store.CreateSite(r.Context(), site)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, responseEnvelope[siteResponse]{
		Code:    0,
		Message: "success",
		Data:    siteToResponse(saved),
	})
}

func (s *Server) listSites(w http.ResponseWriter, r *http.Request) {
	sites, err := s.store.ListSites(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]siteResponse, 0, len(sites))
	for _, site := range sites {
		out = append(out, siteToResponse(site))
	}
	writeJSON(w, http.StatusOK, responseEnvelope[[]siteResponse]{
		Code:    0,
		Message: "success",
		Data:    out,
	})
}

func (s *Server) handleSiteAction(w http.ResponseWriter, r *http.Request) {
	siteID, action, ok := parseSiteAction(r.URL.Path)
	if !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if siteID == "local" && (action == "sync" || action == "inventory" || action == "health") {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	switch {
	case r.Method == http.MethodDelete && action == "":
		s.deleteSite(w, r, siteID)
	case r.Method == http.MethodPost && action == "sync":
		s.syncSite(w, r, siteID)
	case r.Method == http.MethodPost && action == "test-connection":
		s.testSiteConnection(w, r, siteID)
	case r.Method == http.MethodGet && action == "inventory":
		s.getInventory(w, r, siteID)
	case r.Method == http.MethodGet && action == "health":
		s.getHealth(w, r, siteID)
	case r.Method == http.MethodPost && action == "probe":
		s.runProbe(w, r, siteID)
	case r.Method == http.MethodPost && action == "probe/batch":
		s.runBatchProbe(w, r, siteID)
	case r.Method == http.MethodPost && strings.HasPrefix(action, "accounts/") && strings.HasSuffix(action, "/probe"):
		accountID, err := accountIDFromAccountProbeAction(action)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.runAccountProbeRound(w, r, siteID, accountID)
	case r.Method == http.MethodGet && action == "account-controls":
		s.listAccountControls(w, r, siteID)
	case r.Method == http.MethodGet && action == "control-dashboard":
		s.getControlDashboard(w, r, siteID)
	case r.Method == http.MethodPut && strings.HasPrefix(action, "account-controls/"):
		accountID, err := strconv.ParseInt(strings.TrimPrefix(action, "account-controls/"), 10, 64)
		if err != nil || accountID <= 0 {
			writeError(w, http.StatusBadRequest, "invalid account ID")
			return
		}
		s.updateAccountControl(w, r, siteID, accountID)
	case r.Method == http.MethodPost && action == "decisions/run":
		s.runDecisions(w, r, siteID)
	case r.Method == http.MethodPost && action == "monitor/run":
		s.runMonitorCycle(w, r, siteID)
	case r.Method == http.MethodPost && action == "actuator/apply":
		s.applyActuatorPlan(w, r, siteID)
	case r.Method == http.MethodPost && action == "actuator/rollback":
		s.rollbackActuatorRun(w, r, siteID)
	case r.Method == http.MethodGet && action == "actuator/runs":
		s.listActuatorRuns(w, r, siteID)
	case r.Method == http.MethodPost && action == "actuator/restore-due":
		s.restoreDueActuatorSchedules(w, r, siteID)
	case r.Method == http.MethodGet && action == "upstream-keys":
		s.listUpstreamKeys(w, r, siteID)
	case r.Method == http.MethodPost && action == "upstream-keys":
		s.createUpstreamKey(w, r, siteID)
	case r.Method == http.MethodPost && action == "upstream-keys/sync-groups":
		s.syncGroupCostKeys(w, r, siteID)
	case r.Method == http.MethodGet && strings.HasPrefix(action, "upstream-keys/") && strings.HasSuffix(action, "/links"):
		s.listUpstreamKeyLinks(w, r, siteID, strings.TrimSuffix(strings.TrimPrefix(action, "upstream-keys/"), "/links"))
	case r.Method == http.MethodPost && strings.HasPrefix(action, "upstream-keys/") && strings.HasSuffix(action, "/links"):
		s.linkUpstreamKeyAccounts(w, r, siteID, strings.TrimSuffix(strings.TrimPrefix(action, "upstream-keys/"), "/links"))
	case r.Method == http.MethodPost && strings.HasPrefix(action, "upstream-keys/") && strings.HasSuffix(action, "/sync-linked-accounts"):
		s.syncLinkedAccountsWithUpstreamKey(w, r, siteID, strings.TrimSuffix(strings.TrimPrefix(action, "upstream-keys/"), "/sync-linked-accounts"))
	case r.Method == http.MethodPost && strings.HasPrefix(action, "upstream-keys/") && strings.HasSuffix(action, "/reveal"):
		s.revealUpstreamKey(w, r, siteID, strings.TrimSuffix(strings.TrimPrefix(action, "upstream-keys/"), "/reveal"))
	case r.Method == http.MethodPost && action == "balance-samples":
		s.createBalanceSample(w, r, siteID)
	case r.Method == http.MethodGet && action == "balance":
		s.getLatestBalance(w, r, siteID)
	case r.Method == http.MethodPost && action == "balance/sync":
		s.syncBalanceSample(w, r, siteID)
	case r.Method == http.MethodGet && action == "policies":
		s.listMonitoringPolicies(w, r, siteID)
	case r.Method == http.MethodGet && action == "policies/resolve":
		s.resolveMonitoringPolicy(w, r, siteID)
	case r.Method == http.MethodPost && action == "policies":
		s.createMonitoringPolicy(w, r, siteID)
	case r.Method == http.MethodGet && action == "alert-channels":
		s.listAlertChannels(w, r, siteID)
	case r.Method == http.MethodPost && action == "alert-channels":
		s.createAlertChannel(w, r, siteID)
	case r.Method == http.MethodPost && strings.HasPrefix(action, "alert-channels/") && strings.HasSuffix(action, "/test"):
		s.testAlertChannel(w, r, siteID, strings.TrimSuffix(strings.TrimPrefix(action, "alert-channels/"), "/test"))
	case r.Method == http.MethodPost && action == "alerts/dispatch":
		s.dispatchAlertEvent(w, r, siteID)
	case r.Method == http.MethodGet && action == "alert-deliveries":
		s.listAlertDeliveries(w, r, siteID)
	case r.Method == http.MethodGet && action == "events":
		s.listEvents(w, r, siteID)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) deleteSite(w http.ResponseWriter, r *http.Request, siteID string) {
	deleted, err := s.store.DeleteSite(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !deleted {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[map[string]any]{
		Code:    0,
		Message: "success",
		Data:    map[string]any{"site_id": siteID, "deleted": true},
	})
}

func (s *Server) syncSite(w http.ResponseWriter, r *http.Request, siteID string) {
	site, ok, err := s.resolveManagedSite(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	s.syncResolvedSite(w, r, site)
}

func (s *Server) syncResolvedSite(w http.ResponseWriter, r *http.Request, site domain.Site) {
	siteID := site.ID
	if siteID == "" {
		siteID = "local"
	}
	if s.sourceFactory == nil {
		writeError(w, http.StatusBadRequest, "source factory is not configured")
		return
	}
	source := s.sourceFactory(site)
	if source == nil {
		writeError(w, http.StatusBadRequest, "source is not configured")
		return
	}
	result, err := inventory.NewService(source).Sync(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if err := s.store.SaveInventory(r.Context(), siteID, result.Inventory); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[inventoryResponse]{
		Code:    0,
		Message: "success",
		Data: inventoryResponse{
			SiteID:    siteID,
			SyncedAt:  result.SyncedAt.Format("2006-01-02T15:04:05Z07:00"),
			Inventory: result.Inventory,
		},
	})
}

func (s *Server) testSiteConnection(w http.ResponseWriter, r *http.Request, siteID string) {
	site, ok, err := s.resolveManagedSite(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	s.testResolvedSiteConnection(w, r, site)
}

func (s *Server) testResolvedSiteConnection(w http.ResponseWriter, r *http.Request, site domain.Site) {
	siteID := site.ID
	if siteID == "" {
		siteID = "local"
	}
	if s.sourceFactory == nil {
		writeError(w, http.StatusInternalServerError, "source factory is not configured")
		return
	}
	source := s.sourceFactory(site)
	if source == nil {
		writeError(w, http.StatusInternalServerError, "source is not configured")
		return
	}
	checkedAt := time.Now()
	snapshot, err := source.FetchAssetSnapshot(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, responseEnvelope[siteConnectionTestResponse]{
			Code:    0,
			Message: "success",
			Data: siteConnectionTestResponse{
				SiteID:               siteID,
				Success:              false,
				Message:              err.Error(),
				AdminTokenConfigured: strings.TrimSpace(site.AdminToken) != "",
				CheckedAt:            checkedAt.Format("2006-01-02T15:04:05Z07:00"),
			},
		})
		return
	}
	result := siteConnectionTestResponse{
		SiteID:               siteID,
		Success:              true,
		Message:              "连接成功",
		AccountCount:         len(snapshot.Accounts),
		GroupCount:           len(snapshot.Groups),
		AdminTokenConfigured: strings.TrimSpace(site.AdminToken) != "",
		CheckedAt:            checkedAt.Format("2006-01-02T15:04:05Z07:00"),
	}
	_, _ = s.store.SaveEvent(r.Context(), storage.EventRecord{
		SiteID:    siteID,
		Level:     "info",
		EventType: "site_connection_tested",
		Title:     "站点连接测试完成",
		Message:   result.Message,
		Payload: map[string]any{
			"success":       result.Success,
			"account_count": result.AccountCount,
			"group_count":   result.GroupCount,
		},
		CreatedAt: checkedAt,
	})
	writeJSON(w, http.StatusOK, responseEnvelope[siteConnectionTestResponse]{
		Code:    0,
		Message: "success",
		Data:    result,
	})
}

func (s *Server) resolveManagedSite(ctx context.Context, siteID string) (domain.Site, bool, error) {
	site, ok, err := s.store.GetSite(ctx, siteID)
	if err != nil || ok {
		return site, ok, err
	}
	if siteID != "local" {
		return domain.Site{}, false, nil
	}
	local, localOK, err := s.store.GetLocalSite(ctx)
	if err != nil || !localOK {
		return domain.Site{}, localOK, err
	}
	return domain.Site{
		ID:         local.ID,
		Name:       local.Name,
		BaseURL:    local.BaseURL,
		AdminToken: local.AdminToken,
		Role:       domain.SiteRoleLocal,
		Status:     local.Status,
		LastSyncAt: local.LastSyncAt,
		CreatedAt:  local.CreatedAt,
		UpdatedAt:  local.UpdatedAt,
	}, true, nil
}

func emptyInventory() domain.Inventory {
	return domain.Inventory{
		Accounts:           []domain.AccountMirror{},
		Groups:             []domain.GroupMirror{},
		AccountGroupHealth: []domain.AccountGroupHealth{},
		Platforms:          map[string]domain.PlatformSummary{},
	}
}

func (s *Server) listAccountControls(w http.ResponseWriter, r *http.Request, siteID string) {
	record, ok, err := s.store.GetLatestInventory(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	inv := emptyInventory()
	if ok {
		inv = record.Inventory
	}
	states, err := s.store.ListAccountControlStates(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	stateByAccount := make(map[int64]storage.AccountControlStateRecord, len(states))
	for _, state := range states {
		stateByAccount[state.AccountID] = state
	}
	groupNames := groupNamesByAccount(inv)
	out := make([]accountControlResponse, 0, len(inv.Accounts))
	for _, account := range inv.Accounts {
		state, ok := stateByAccount[account.RemoteID]
		if !ok {
			state = defaultAccountControlState(siteID, account.RemoteID)
		}
		probeRun, hasProbeRun, err := s.store.GetLatestProbeRun(r.Context(), siteID, account.RemoteID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		out = append(out, accountControlToResponse(account, groupNames[account.RemoteID], state, probeRun, hasProbeRun))
	}
	writeJSON(w, http.StatusOK, responseEnvelope[[]accountControlResponse]{
		Code:    0,
		Message: "success",
		Data:    out,
	})
}

func (s *Server) getControlDashboard(w http.ResponseWriter, r *http.Request, siteID string) {
	record, ok, err := s.store.GetLatestInventory(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	inv := emptyInventory()
	if ok {
		inv = record.Inventory
	}
	states, err := s.store.ListAccountControlStates(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	stateByAccount := make(map[int64]storage.AccountControlStateRecord, len(states))
	for _, state := range states {
		stateByAccount[state.AccountID] = state
	}
	groupNames := groupNamesByAccount(inv)
	out := controlDashboardResponse{TotalAccounts: len(inv.Accounts)}
	for _, account := range inv.Accounts {
		state, ok := stateByAccount[account.RemoteID]
		if !ok {
			state = defaultAccountControlState(siteID, account.RemoteID)
		}
		if state.MonitorEnabled {
			out.MonitorEnabledAccounts++
		}
		if state.Managed {
			out.ManagedAccounts++
		}
		switch state.ControlState {
		case control.ControlStateManagedHealthy, control.ControlStateRestored:
			out.HealthyAccounts++
		case control.ControlStateSuspect:
			out.DegradedAccounts++
			out.ProblemAccounts = append(out.ProblemAccounts, accountControlToResponse(account, groupNames[account.RemoteID], state, storage.ProbeRunRecord{}, false))
		case control.ControlStateTempUnschedulable:
			out.TempUnschedulableAccounts++
			out.ProblemAccounts = append(out.ProblemAccounts, accountControlToResponse(account, groupNames[account.RemoteID], state, storage.ProbeRunRecord{}, false))
		case control.ControlStateTemporarilyDisabled:
			out.DisabledByPoolAccounts++
			out.ProblemAccounts = append(out.ProblemAccounts, accountControlToResponse(account, groupNames[account.RemoteID], state, storage.ProbeRunRecord{}, false))
		case control.ControlStateRecovering:
			out.RecoveringAccounts++
			out.ProblemAccounts = append(out.ProblemAccounts, accountControlToResponse(account, groupNames[account.RemoteID], state, storage.ProbeRunRecord{}, false))
		case control.ControlStateUnmanaged, "":
			out.UnmanagedAccounts++
		}
	}
	events, err := s.store.ListEvents(r.Context(), siteID, 10)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out.RecentEvents = events
	writeJSON(w, http.StatusOK, responseEnvelope[controlDashboardResponse]{
		Code:    0,
		Message: "success",
		Data:    out,
	})
}

func (s *Server) updateAccountControl(w http.ResponseWriter, r *http.Request, siteID string, accountID int64) {
	var req struct {
		MonitorEnabled *bool  `json:"monitor_enabled"`
		Managed        *bool  `json:"managed"`
		ManualPaused   *bool  `json:"manual_paused"`
		PolicyID       string `json:"policy_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	previous, ok, err := s.store.GetAccountControlState(r.Context(), siteID, accountID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	state := previous
	if !ok {
		state = defaultAccountControlState(siteID, accountID)
	}
	if req.MonitorEnabled != nil {
		state.MonitorEnabled = *req.MonitorEnabled
	}
	if req.Managed != nil {
		state.Managed = *req.Managed
	}
	if req.ManualPaused != nil {
		state.ManualPaused = *req.ManualPaused
	}
	state.PolicyID = strings.TrimSpace(req.PolicyID)
	state.ControlState = accountControlStateFromFlags(state)
	saved, err := s.store.SaveAccountControlState(r.Context(), state)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.saveAccountControlToggleEvents(r.Context(), previous, saved, ok)
	account, _ := findInventoryAccount(r.Context(), s.store, siteID, accountID)
	probeRun, hasProbeRun, err := s.store.GetLatestProbeRun(r.Context(), siteID, accountID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[accountControlResponse]{
		Code:    0,
		Message: "success",
		Data:    accountControlToResponse(account, nil, saved, probeRun, hasProbeRun),
	})
}

func (s *Server) saveAccountControlToggleEvents(ctx context.Context, previous storage.AccountControlStateRecord, current storage.AccountControlStateRecord, hadPrevious bool) {
	prevMonitor := false
	prevManaged := false
	if hadPrevious {
		prevMonitor = previous.MonitorEnabled
		prevManaged = previous.Managed
	}
	now := time.Now()
	if prevMonitor != current.MonitorEnabled {
		eventType := "account_monitoring_disabled"
		title := "账号监控已关闭"
		if current.MonitorEnabled {
			eventType = "account_monitoring_enabled"
			title = "账号监控已开启"
		}
		_, _ = s.store.SaveEvent(ctx, storage.EventRecord{
			SiteID:    current.SiteID,
			AccountID: current.AccountID,
			Level:     "info",
			EventType: eventType,
			Title:     title,
			Payload: map[string]any{
				"monitor_enabled": current.MonitorEnabled,
				"managed":         current.Managed,
				"control_state":   current.ControlState,
			},
			CreatedAt: now,
		})
	}
	if prevManaged != current.Managed {
		eventType := "account_management_disabled"
		title := "账号托管已关闭"
		if current.Managed {
			eventType = "account_management_enabled"
			title = "账号托管已开启"
		}
		_, _ = s.store.SaveEvent(ctx, storage.EventRecord{
			SiteID:    current.SiteID,
			AccountID: current.AccountID,
			Level:     "info",
			EventType: eventType,
			Title:     title,
			Payload: map[string]any{
				"monitor_enabled": current.MonitorEnabled,
				"managed":         current.Managed,
				"control_state":   current.ControlState,
			},
			CreatedAt: now,
		})
	}
}

func defaultAccountControlState(siteID string, accountID int64) storage.AccountControlStateRecord {
	return storage.AccountControlStateRecord{
		SiteID:       siteID,
		AccountID:    accountID,
		ControlState: control.ControlStateUnmanaged,
	}
}

func accountControlStateFromFlags(state storage.AccountControlStateRecord) string {
	switch {
	case state.ManualPaused:
		return control.ControlStateManualPaused
	case !state.MonitorEnabled:
		return control.ControlStateUnmanaged
	case state.Managed:
		return control.ControlStateManagedHealthy
	default:
		return control.ControlStateObserving
	}
}

func accountControlToResponse(account domain.AccountMirror, groupNames []string, state storage.AccountControlStateRecord, probeRun storage.ProbeRunRecord, hasProbeRun bool) accountControlResponse {
	resp := accountControlResponse{
		AccountID:            state.AccountID,
		AccountName:          account.Name,
		Platform:             account.Platform,
		GroupNames:           append([]string(nil), groupNames...),
		Priority:             account.Priority,
		RateMultiplier:       account.RateMultiplier,
		MonitorEnabled:       state.MonitorEnabled,
		Managed:              state.Managed,
		ManualPaused:         state.ManualPaused,
		ControlState:         state.ControlState,
		PolicyID:             state.PolicyID,
		ConsecutiveFailures:  state.ConsecutiveFailures,
		ConsecutiveSuccesses: state.ConsecutiveSuccesses,
	}
	if resp.ControlState == "" {
		resp.ControlState = accountControlStateFromFlags(state)
	}
	if hasProbeRun {
		probeAt := probeRun.FinishedAt
		if probeAt.IsZero() {
			probeAt = probeRun.StartedAt
		}
		if !probeAt.IsZero() {
			resp.LastProbeAt = probeAt.Format(time.RFC3339)
		}
		resp.LastProbeStatus = probeRun.Status
	} else if state.LastProbeAt != nil {
		resp.LastProbeAt = state.LastProbeAt.Format(time.RFC3339)
	}
	return resp
}

func groupNamesByAccount(inv domain.Inventory) map[int64][]string {
	groupNameByID := make(map[int64]string, len(inv.Groups))
	for _, group := range inv.Groups {
		groupNameByID[group.RemoteID] = group.Name
	}
	out := make(map[int64][]string, len(inv.Accounts))
	for _, account := range inv.Accounts {
		names := make([]string, 0, len(account.GroupIDs))
		for _, groupID := range account.GroupIDs {
			if name := strings.TrimSpace(groupNameByID[groupID]); name != "" {
				names = append(names, name)
			}
		}
		out[account.RemoteID] = names
	}
	return out
}

func findInventoryAccount(ctx context.Context, store Store, siteID string, accountID int64) (domain.AccountMirror, bool) {
	record, ok, err := store.GetLatestInventory(ctx, siteID)
	if err != nil || !ok {
		return domain.AccountMirror{RemoteID: accountID}, false
	}
	for _, account := range record.Inventory.Accounts {
		if account.RemoteID == accountID {
			return account, true
		}
	}
	return domain.AccountMirror{RemoteID: accountID}, false
}

func (s *Server) findInventoryAccount(ctx context.Context, siteID string, accountID int64) (domain.AccountMirror, bool, error) {
	record, ok, err := s.store.GetLatestInventory(ctx, siteID)
	if err != nil {
		return domain.AccountMirror{}, false, err
	}
	if !ok {
		return domain.AccountMirror{}, false, nil
	}
	for _, account := range record.Inventory.Accounts {
		if account.RemoteID == accountID {
			return account, true, nil
		}
	}
	return domain.AccountMirror{}, false, nil
}

func (s *Server) resolveControlPolicyForAccount(ctx context.Context, siteID string, account domain.AccountMirror) (control.ControlPolicy, []string, error) {
	policies, err := s.store.ListMonitoringPolicies(ctx, siteID)
	if err != nil {
		return control.ControlPolicy{}, nil, err
	}
	resolved, matched := policyresolver.ResolveMonitoringPolicy(policies, policyresolver.Context{
		SiteID:    siteID,
		Platform:  account.Platform,
		GroupIDs:  append([]int64(nil), account.GroupIDs...),
		AccountID: account.RemoteID,
	})
	matchedIDs := make([]string, 0, len(matched))
	for _, policy := range matched {
		matchedIDs = append(matchedIDs, policy.ID)
	}
	controlPolicy := control.ControlPolicyFromRecord(resolved)
	controlPolicy.SiteID = siteID
	controlPolicy.AccountID = account.RemoteID
	if controlPolicy.RequestTimeoutMS <= 0 {
		controlPolicy.RequestTimeoutMS = control.DefaultRequestTimeoutMS
	}
	return controlPolicy, matchedIDs, nil
}

func (s *Server) dispatchHealthResult(ctx context.Context, siteID string, account domain.AccountMirror) (health.Result, error) {
	state, hasState, err := s.store.GetAccountControlState(ctx, siteID, account.RemoteID)
	if err != nil {
		return health.Result{}, err
	}
	probeRun, hasProbeRun, err := s.store.GetLatestProbeRun(ctx, siteID, account.RemoteID)
	if err != nil {
		return health.Result{}, err
	}
	policy, _, err := s.resolveControlPolicyForAccount(ctx, siteID, account)
	if err != nil {
		return health.Result{}, err
	}
	return dispatchscore.Evaluate(account, state, hasState, probeRun, hasProbeRun, policy), nil
}

func selectProbeModels(policy control.ControlPolicy, account domain.AccountMirror, override []string) []string {
	models := cleanStringList(override)
	if len(models) == 0 {
		models = cleanStringList(policy.Models)
	}
	if len(models) == 0 {
		models = cleanStringList(account.AvailableModels)
	}
	if len(models) == 0 {
		return nil
	}
	maxModels := policy.MaxModelsPerRound
	if maxModels <= 0 {
		maxModels = control.DefaultMaxModelsPerRound
	}
	if maxModels > len(models) {
		maxModels = len(models)
	}
	return append([]string(nil), models[:maxModels]...)
}

func cleanStringList(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func probeRunResultFromProbe(model string, result probe.Result) storage.ProbeRunResultRecord {
	status := "failed"
	if result.Status == probe.StatusOperational {
		status = "success"
	}
	return storage.ProbeRunResultRecord{
		Model:      model,
		Status:     status,
		StatusCode: result.StatusCode,
		LatencyMS:  result.LatencyMS,
		TTFTMS:     result.TTFTMS,
		Message:    result.Message,
		CreatedAt:  time.Now(),
	}
}

func probeStatusFromRunResult(status string) string {
	if status == "success" {
		return probe.StatusOperational
	}
	return probe.StatusFailed
}

func (s *Server) getInventory(w http.ResponseWriter, r *http.Request, siteID string) {
	site, siteFound, err := s.resolveManagedSite(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !siteFound {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	record, ok, err := s.store.GetLatestInventory(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		writeJSON(w, http.StatusOK, responseEnvelope[inventoryResponse]{
			Code:    0,
			Message: "success",
			Data: inventoryResponse{
				SiteID:    site.ID,
				Inventory: emptyInventory(),
			},
		})
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[inventoryResponse]{
		Code:    0,
		Message: "success",
		Data: inventoryResponse{
			SiteID:    siteID,
			SyncedAt:  record.SyncedAt.Format("2006-01-02T15:04:05Z07:00"),
			Inventory: record.Inventory,
		},
	})
}

func (s *Server) getHealth(w http.ResponseWriter, r *http.Request, siteID string) {
	_, siteFound, err := s.resolveManagedSite(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !siteFound {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	record, ok, err := s.store.GetLatestInventory(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		writeJSON(w, http.StatusOK, responseEnvelope[healthResponse]{
			Code:    0,
			Message: "success",
			Data: healthResponse{
				SiteID:        siteID,
				Accounts:      []accountHealthResponse{},
				AccountGroups: []domain.AccountGroupHealth{},
				Platforms:     map[string]domain.PlatformSummary{},
			},
		})
		return
	}
	if siteID == "local" {
		response, ok, err := s.localHealthFromSnapshot(r.Context(), siteID, record)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if ok {
			writeJSON(w, http.StatusOK, responseEnvelope[healthResponse]{
				Code:    0,
				Message: "success",
				Data:    response,
			})
			return
		}
	}
	accounts := make([]accountHealthResponse, 0, len(record.Inventory.Accounts))
	accountGroups := make([]domain.AccountGroupHealth, 0, len(record.Inventory.AccountGroupHealth))
	platforms := map[string]domain.PlatformSummary{}
	scoreTotals := map[string]float64{}
	healthByAccount := map[int64]health.Result{}
	for _, account := range record.Inventory.Accounts {
		result, err := s.dispatchHealthResult(r.Context(), siteID, account)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		healthByAccount[account.RemoteID] = result
		lastProbe := s.latestProbeResponse(r.Context(), siteID, account.RemoteID)
		accounts = append(accounts, accountHealthResponse{
			AccountID:   account.RemoteID,
			Name:        account.Name,
			Platform:    account.Platform,
			Score:       result.Score,
			HealthState: result.HealthState,
			Source:      result.Source,
			NeedsProbe:  result.NeedsProbe,
			ProbeReason: result.ProbeReason,
			Deductions:  result.Deductions,
			LastProbe:   lastProbe,
		})
		summary := platforms[account.Platform]
		summary.Platform = account.Platform
		summary.AccountCount++
		if result.HealthState == "healthy" || result.HealthState == "degraded" {
			summary.SchedulableCount++
		} else {
			summary.AbnormalCount++
		}
		scoreTotals[account.Platform] += result.Score
		summary.AverageStabilityScore = scoreTotals[account.Platform] / float64(summary.AccountCount)
		platforms[account.Platform] = summary
	}
	for _, accountGroup := range record.Inventory.AccountGroupHealth {
		if result, ok := healthByAccount[accountGroup.AccountID]; ok {
			accountGroup.Score = result.Score
			accountGroup.HealthState = result.HealthState
		}
		accountGroups = append(accountGroups, accountGroup)
	}
	writeJSON(w, http.StatusOK, responseEnvelope[healthResponse]{
		Code:    0,
		Message: "success",
		Data: healthResponse{
			SiteID:        siteID,
			SyncedAt:      record.SyncedAt.Format("2006-01-02T15:04:05Z07:00"),
			Accounts:      accounts,
			AccountGroups: accountGroups,
			Platforms:     platforms,
		},
	})
}

func (s *Server) localHealthFromSnapshot(ctx context.Context, siteID string, inventory storage.InventoryRecord) (healthResponse, bool, error) {
	record, ok, err := s.store.GetLatestAccountHealthSnapshot(ctx, siteID)
	if err != nil || !ok {
		return healthResponse{}, false, err
	}
	accounts := make([]accountHealthResponse, 0, len(record.Accounts))
	accountGroups := make([]domain.AccountGroupHealth, 0, len(inventory.Inventory.AccountGroupHealth))
	platforms := map[string]domain.PlatformSummary{}
	scoreTotals := map[string]float64{}
	snapshotsByAccount := map[int64]storage.AccountHealthSnapshot{}
	for _, account := range record.Accounts {
		snapshotsByAccount[account.AccountID] = account
		accounts = append(accounts, accountHealthResponse{
			AccountID:   account.AccountID,
			Name:        account.Name,
			Platform:    account.Platform,
			Score:       account.Score,
			HealthState: account.HealthState,
			Source:      account.Source,
			NeedsProbe:  account.ProbeCandidate,
			ProbeReason: account.ProbeReason,
			Deductions:  account.Deductions,
		})
		summary := platforms[account.Platform]
		summary.Platform = account.Platform
		summary.AccountCount++
		if account.Schedulable && (account.HealthState == "healthy" || account.HealthState == "degraded") {
			summary.SchedulableCount++
		}
		if account.HealthState != "healthy" && account.HealthState != "degraded" {
			summary.AbnormalCount++
		}
		scoreTotals[account.Platform] += account.Score
		summary.AverageStabilityScore = scoreTotals[account.Platform] / float64(summary.AccountCount)
		platforms[account.Platform] = summary
		for _, group := range account.Groups {
			accountGroups = append(accountGroups, domain.AccountGroupHealth{
				AccountID:     account.AccountID,
				AccountName:   account.Name,
				GroupID:       group.GroupID,
				GroupName:     group.GroupName,
				Platform:      account.Platform,
				Score:         account.Score,
				HealthState:   account.HealthState,
				CostCNYPerUSD: account.CostCNYPerUSD,
			})
		}
	}
	if len(accountGroups) == 0 {
		accountGroups = append(accountGroups, inventory.Inventory.AccountGroupHealth...)
		for i := range accountGroups {
			if account, ok := snapshotsByAccount[accountGroups[i].AccountID]; ok {
				accountGroups[i].Score = account.Score
				accountGroups[i].HealthState = account.HealthState
				accountGroups[i].CostCNYPerUSD = account.CostCNYPerUSD
			}
		}
	}
	return healthResponse{
		SiteID:        siteID,
		SyncedAt:      record.GeneratedAt.Format("2006-01-02T15:04:05Z07:00"),
		Accounts:      accounts,
		AccountGroups: accountGroups,
		Platforms:     platforms,
	}, true, nil
}

func (s *Server) runDecisions(w http.ResponseWriter, r *http.Request, siteID string) {
	var req struct {
		Mode                   string `json:"mode"`
		HealthyPriorityBuckets []int  `json:"healthy_priority_buckets"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	_, siteFound, err := s.resolveManagedSite(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !siteFound {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	record, ok, err := s.store.GetLatestInventory(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "inventory not found")
		return
	}
	results := map[int64]health.Result{}
	for _, account := range record.Inventory.Accounts {
		result, err := s.dispatchHealthResult(r.Context(), siteID, account)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		results[account.RemoteID] = result
	}
	policy := s.decisionPolicyForRun(r.Context(), siteID, req.Mode, req.HealthyPriorityBuckets)
	costs := s.accountCostMap(r.Context(), siteID, record.Inventory.Accounts)
	plan := decision.NewEngine(policy).BuildShadowPlanWithCosts(siteID, record.Inventory.Accounts, results, costs)
	savedPlan, err := s.store.SaveDecisionPlan(r.Context(), decisionPlanToRecord(plan))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if _, err := s.store.SaveEvent(r.Context(), storage.EventRecord{
		SiteID:    siteID,
		Level:     "info",
		EventType: "decision_generated",
		Title:     "调度方案已生成",
		Message:   actionCountMessage(len(savedPlan.Actions)),
		Payload: map[string]any{
			"plan_id":      savedPlan.ID,
			"action_count": len(savedPlan.Actions),
			"mode":         savedPlan.Mode,
		},
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[decisionResponse]{
		Code:    0,
		Message: "success",
		Data:    savedPlan,
	})
}

func (s *Server) runMonitorCycle(w http.ResponseWriter, r *http.Request, siteID string) {
	var req struct {
		SyncInventory  bool   `json:"sync_inventory"`
		ApplyMode      string `json:"apply_mode"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	service := monitor.NewService(monitor.Config{
		Store: s.store,
		InventorySourceFactory: func(site domain.Site) monitor.InventorySource {
			if s.sourceFactory == nil {
				return nil
			}
			return s.sourceFactory(site)
		},
		PassiveSignalSourceFactory: func(site domain.Site) monitor.PassiveSignalSource {
			if s.signalSourceFactory == nil {
				return nil
			}
			return s.signalSourceFactory(site)
		},
		ActuatorTargetFactory: func(site domain.Site) actuator.Target {
			if s.actuatorTargetFactory == nil {
				return nil
			}
			return s.actuatorTargetFactory(site)
		},
	})
	summary, err := service.RunOnce(r.Context(), monitor.RunRequest{
		SiteID:         siteID,
		SyncInventory:  req.SyncInventory,
		ApplyMode:      strings.TrimSpace(req.ApplyMode),
		IdempotencyKey: strings.TrimSpace(req.IdempotencyKey),
	})
	if err != nil {
		status := http.StatusInternalServerError
		switch err.Error() {
		case "site not found", "inventory not found":
			status = http.StatusNotFound
		case "inventory source factory is not configured", "inventory source is not configured":
			status = http.StatusBadRequest
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[monitorRunResponse]{
		Code:    0,
		Message: "success",
		Data:    summary,
	})
}

func (s *Server) listEvents(w http.ResponseWriter, r *http.Request, siteID string) {
	if _, ok, err := s.resolveManagedSite(r.Context(), siteID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	events, err := s.store.ListEvents(r.Context(), siteID, 50)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[[]eventResponse]{
		Code:    0,
		Message: "success",
		Data:    events,
	})
}

func (s *Server) createUpstreamKey(w http.ResponseWriter, r *http.Request, siteID string) {
	if _, ok, err := s.resolveManagedSite(r.Context(), siteID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	var req struct {
		Name                    string  `json:"name"`
		Platform                string  `json:"platform"`
		GroupID                 int64   `json:"group_id"`
		GroupName               string  `json:"group_name"`
		GroupRateMultiplier     float64 `json:"group_rate_multiplier"`
		RechargeRatioCNYPerUSDT float64 `json:"recharge_ratio_cny_per_usdt"`
		KeyPrefix               string  `json:"key_prefix"`
		KeyPlaintext            string  `json:"key_plaintext"`
		Source                  string  `json:"source"`
		Status                  string  `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	keyPrefix := strings.TrimSpace(req.KeyPrefix)
	keySuffix := ""
	encryptedPlaintext := ""
	keyPlaintext := strings.TrimSpace(req.KeyPlaintext)
	if keyPlaintext != "" {
		if s.secretSealer == nil {
			writeError(w, http.StatusBadRequest, "secret sealer is not configured")
			return
		}
		sealed, err := s.secretSealer.Seal(keyPlaintext)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		encryptedPlaintext = sealed
		keyPrefix, keySuffix = secretPrefixSuffix(keyPlaintext)
	}
	key, err := s.store.SaveUpstreamKey(r.Context(), storage.UpstreamKeyRecord{
		SiteID:                  siteID,
		Name:                    strings.TrimSpace(req.Name),
		Platform:                strings.TrimSpace(req.Platform),
		GroupID:                 req.GroupID,
		GroupName:               strings.TrimSpace(req.GroupName),
		GroupRateMultiplier:     req.GroupRateMultiplier,
		RechargeRatioCNYPerUSDT: req.RechargeRatioCNYPerUSDT,
		KeyPrefix:               keyPrefix,
		KeySuffix:               keySuffix,
		KeyPlaintextEncrypted:   encryptedPlaintext,
		Source:                  strings.TrimSpace(req.Source),
		Status:                  strings.TrimSpace(req.Status),
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.store.SaveCostSnapshot(r.Context(), storage.CostSnapshotRecord{
		SiteID:        siteID,
		UpstreamKeyID: key.ID,
		CostCNYPerUSD: key.CostCNYPerUSD,
		Reason:        "upstream_key_saved",
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, _ = s.store.SaveEvent(r.Context(), storage.EventRecord{
		SiteID:    siteID,
		Level:     "info",
		EventType: "cost_changed",
		Title:     "上游密钥成本快照已生成",
		Message:   fmt.Sprintf("当前成本 %.6f CNY/USD", key.CostCNYPerUSD),
		Payload: map[string]any{
			"upstream_key_id":  key.ID,
			"cost_cny_per_usd": key.CostCNYPerUSD,
		},
	})
	writeJSON(w, http.StatusCreated, responseEnvelope[upstreamKeyResponse]{
		Code:    0,
		Message: "success",
		Data:    key,
	})
}

func (s *Server) listUpstreamKeys(w http.ResponseWriter, r *http.Request, siteID string) {
	if _, ok, err := s.resolveManagedSite(r.Context(), siteID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	keys, err := s.store.ListUpstreamKeys(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[[]upstreamKeyResponse]{
		Code:    0,
		Message: "success",
		Data:    keys,
	})
}

func (s *Server) revealUpstreamKey(w http.ResponseWriter, r *http.Request, siteID string, keyID string) {
	if _, ok, err := s.resolveManagedSite(r.Context(), siteID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	keyID = strings.TrimSpace(keyID)
	if keyID == "" {
		writeError(w, http.StatusBadRequest, "key ID is required")
		return
	}
	key, ok, err := s.store.GetUpstreamKey(r.Context(), keyID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok || key.SiteID != siteID {
		writeError(w, http.StatusNotFound, "upstream key not found")
		return
	}
	if key.KeyPlaintextEncrypted == "" {
		writeError(w, http.StatusBadRequest, "upstream key plaintext is unavailable")
		return
	}
	if s.secretSealer == nil {
		writeError(w, http.StatusBadRequest, "secret sealer is not configured")
		return
	}
	plaintext, err := s.secretSealer.Open(key.KeyPlaintextEncrypted)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	_, _ = s.store.SaveEvent(r.Context(), storage.EventRecord{
		SiteID:    siteID,
		Level:     "warning",
		EventType: "upstream_key_revealed",
		Title:     "上游密钥明文已查看",
		Message:   "请确认仅在必要操作中查看密钥明文",
		Payload: map[string]any{
			"key_id":   key.ID,
			"key_name": key.Name,
		},
	})
	writeJSON(w, http.StatusOK, responseEnvelope[upstreamKeyRevealResponse]{
		Code:    0,
		Message: "success",
		Data: upstreamKeyRevealResponse{
			KeyID:        key.ID,
			KeyPlaintext: plaintext,
		},
	})
}

func (s *Server) linkUpstreamKeyAccounts(w http.ResponseWriter, r *http.Request, siteID string, keyID string) {
	if _, ok, err := s.resolveManagedSite(r.Context(), siteID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	keyID = strings.TrimSpace(keyID)
	key, ok, err := s.store.GetUpstreamKey(r.Context(), keyID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok || key.SiteID != siteID {
		writeError(w, http.StatusNotFound, "upstream key not found")
		return
	}
	var req struct {
		Accounts []struct {
			AccountID   int64  `json:"account_id"`
			AccountName string `json:"account_name"`
		} `json:"accounts"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if len(req.Accounts) == 0 {
		writeError(w, http.StatusBadRequest, "accounts are required")
		return
	}
	links := make([]storage.UpstreamKeyAccountLinkRecord, 0, len(req.Accounts))
	for _, account := range req.Accounts {
		link, err := s.store.SaveUpstreamKeyAccountLink(r.Context(), storage.UpstreamKeyAccountLinkRecord{
			SiteID:        siteID,
			UpstreamKeyID: key.ID,
			AccountID:     account.AccountID,
			AccountName:   strings.TrimSpace(account.AccountName),
			Status:        "linked",
		})
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		links = append(links, link)
	}
	_, _ = s.store.SaveEvent(r.Context(), storage.EventRecord{
		SiteID:    siteID,
		Level:     "info",
		EventType: "upstream_key_linked",
		Title:     "上游密钥已关联账号",
		Message:   fmt.Sprintf("已关联 %d 个账号", len(links)),
		Payload: map[string]any{
			"key_id":        key.ID,
			"account_count": len(links),
		},
	})
	writeJSON(w, http.StatusOK, responseEnvelope[[]upstreamKeyAccountLinkResponse]{
		Code:    0,
		Message: "success",
		Data:    links,
	})
}

func (s *Server) listUpstreamKeyLinks(w http.ResponseWriter, r *http.Request, siteID string, keyID string) {
	if _, ok, err := s.resolveManagedSite(r.Context(), siteID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	keyID = strings.TrimSpace(keyID)
	key, ok, err := s.store.GetUpstreamKey(r.Context(), keyID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok || key.SiteID != siteID {
		writeError(w, http.StatusNotFound, "upstream key not found")
		return
	}
	links, err := s.store.ListUpstreamKeyAccountLinks(r.Context(), siteID, key.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[[]upstreamKeyAccountLinkResponse]{
		Code:    0,
		Message: "success",
		Data:    links,
	})
}

func (s *Server) syncLinkedAccountsWithUpstreamKey(w http.ResponseWriter, r *http.Request, siteID string, keyID string) {
	site, ok, err := s.resolveManagedSite(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	keyID = strings.TrimSpace(keyID)
	key, ok, err := s.store.GetUpstreamKey(r.Context(), keyID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok || key.SiteID != siteID {
		writeError(w, http.StatusNotFound, "upstream key not found")
		return
	}
	if key.KeyPlaintextEncrypted == "" {
		writeError(w, http.StatusBadRequest, "upstream key plaintext is unavailable")
		return
	}
	if s.secretSealer == nil {
		writeError(w, http.StatusBadRequest, "secret sealer is not configured")
		return
	}
	if s.actuatorTargetFactory == nil {
		writeError(w, http.StatusInternalServerError, "actuator target factory is not configured")
		return
	}
	target := s.actuatorTargetFactory(site)
	if target == nil {
		writeError(w, http.StatusInternalServerError, "actuator target is not configured")
		return
	}
	plaintext, err := s.secretSealer.Open(key.KeyPlaintextEncrypted)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	links, err := s.store.ListUpstreamKeyAccountLinks(r.Context(), siteID, key.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if len(links) == 0 {
		writeError(w, http.StatusBadRequest, "linked accounts are required")
		return
	}
	response := upstreamKeySyncResponse{KeyID: key.ID}
	now := time.Now()
	for _, link := range links {
		if err := target.UpdateAccountCredentials(r.Context(), link.AccountID, map[string]any{"api_key": plaintext}); err != nil {
			response.FailedCount++
			response.Errors = append(response.Errors, fmt.Sprintf("account %d: %s", link.AccountID, err.Error()))
			continue
		}
		response.SyncedCount++
		link.LastSyncedAt = now
		link.Status = "synced"
		if _, err := s.store.SaveUpstreamKeyAccountLink(r.Context(), link); err != nil {
			response.FailedCount++
			response.Errors = append(response.Errors, fmt.Sprintf("account %d mark synced: %s", link.AccountID, err.Error()))
		}
	}
	_, _ = s.store.SaveEvent(r.Context(), storage.EventRecord{
		SiteID:    siteID,
		Level:     "info",
		EventType: "upstream_key_synced",
		Title:     "上游密钥已同步到关联账号",
		Message:   fmt.Sprintf("成功 %d 个，失败 %d 个", response.SyncedCount, response.FailedCount),
		Payload: map[string]any{
			"key_id":       key.ID,
			"synced_count": response.SyncedCount,
			"failed_count": response.FailedCount,
		},
	})
	writeJSON(w, http.StatusOK, responseEnvelope[upstreamKeySyncResponse]{
		Code:    0,
		Message: "success",
		Data:    response,
	})
}

func (s *Server) syncGroupCostKeys(w http.ResponseWriter, r *http.Request, siteID string) {
	site, ok, err := s.resolveManagedSite(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	if s.sourceFactory == nil {
		writeError(w, http.StatusInternalServerError, "source factory is not configured")
		return
	}
	var req struct {
		RechargeRatioCNYPerUSDT float64 `json:"recharge_ratio_cny_per_usdt"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.RechargeRatioCNYPerUSDT <= 0 {
		writeError(w, http.StatusBadRequest, "recharge ratio is required")
		return
	}
	source := s.sourceFactory(site)
	if source == nil {
		writeError(w, http.StatusInternalServerError, "source is not configured")
		return
	}
	snapshot, err := source.FetchAssetSnapshot(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	existingKeys, err := s.store.ListUpstreamKeys(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	existingByGroupID := map[int64]storage.UpstreamKeyRecord{}
	for _, key := range existingKeys {
		if key.Source == "api_group_sync" && key.GroupID > 0 {
			existingByGroupID[key.GroupID] = key
		}
	}

	synced := make([]storage.UpstreamKeyRecord, 0, len(snapshot.Groups))
	for _, group := range snapshot.Groups {
		if group.RemoteID <= 0 {
			continue
		}
		record := existingByGroupID[group.RemoteID]
		beforeCost := record.CostCNYPerUSD
		record.SiteID = siteID
		record.Name = "Group: " + strings.TrimSpace(group.Name)
		record.Platform = strings.TrimSpace(group.Platform)
		record.GroupID = group.RemoteID
		record.GroupName = strings.TrimSpace(group.Name)
		record.GroupRateMultiplier = group.RateMultiplier
		record.RechargeRatioCNYPerUSDT = req.RechargeRatioCNYPerUSDT
		record.Source = "api_group_sync"
		record.Status = group.Status
		saved, err := s.store.SaveUpstreamKey(r.Context(), record)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if record.ID == "" || !floatEqual(beforeCost, saved.CostCNYPerUSD) {
			if _, err := s.store.SaveCostSnapshot(r.Context(), storage.CostSnapshotRecord{
				SiteID:        siteID,
				UpstreamKeyID: saved.ID,
				CostCNYPerUSD: saved.CostCNYPerUSD,
				Reason:        "group_cost_synced",
			}); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
		}
		synced = append(synced, saved)
	}
	_, _ = s.store.SaveEvent(r.Context(), storage.EventRecord{
		SiteID:    siteID,
		Level:     "info",
		EventType: "group_cost_synced",
		Title:     "分组成本配置已同步",
		Message:   fmt.Sprintf("已同步 %d 个分组成本", len(synced)),
		Payload: map[string]any{
			"group_count": len(synced),
		},
	})
	writeJSON(w, http.StatusOK, responseEnvelope[[]upstreamKeyResponse]{
		Code:    0,
		Message: "success",
		Data:    synced,
	})
}

func (s *Server) createBalanceSample(w http.ResponseWriter, r *http.Request, siteID string) {
	if _, ok, err := s.resolveManagedSite(r.Context(), siteID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	var req struct {
		AvailableCredit float64 `json:"available_credit"`
		Source          string  `json:"source"`
		BurnRate1H      float64 `json:"burn_rate_1h"`
		BurnRate6H      float64 `json:"burn_rate_6h"`
		BurnRate24H     float64 `json:"burn_rate_24h"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	sample, err := s.store.SaveBalanceSample(r.Context(), storage.BalanceSampleRecord{
		SiteID:          siteID,
		AvailableCredit: req.AvailableCredit,
		Source:          strings.TrimSpace(req.Source),
		BurnRate1H:      req.BurnRate1H,
		BurnRate6H:      req.BurnRate6H,
		BurnRate24H:     req.BurnRate24H,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if sample.Level == "warning" || sample.Level == "critical" || sample.Level == "emergency" {
		if err := s.saveAndBroadcastEvent(r.Context(), storage.EventRecord{
			SiteID:    siteID,
			Level:     sample.Level,
			EventType: "balance_low",
			Title:     "上游余额已触发阈值",
			Message:   fmt.Sprintf("当前余额 %.6f，预计 %.2f 小时耗尽", sample.AvailableCredit, sample.ETAHours),
			Payload: map[string]any{
				"available_credit": sample.AvailableCredit,
				"eta_hours":        sample.ETAHours,
				"level":            sample.Level,
			},
		}); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	writeJSON(w, http.StatusCreated, responseEnvelope[balanceSampleResponse]{
		Code:    0,
		Message: "success",
		Data:    sample,
	})
}

func (s *Server) getLatestBalance(w http.ResponseWriter, r *http.Request, siteID string) {
	if _, ok, err := s.resolveManagedSite(r.Context(), siteID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	sample, ok, err := s.store.GetLatestBalanceSample(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		writeJSON(w, http.StatusOK, responseEnvelope[*storage.BalanceSampleRecord]{
			Code:    0,
			Message: "success",
			Data:    nil,
		})
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[balanceSampleResponse]{
		Code:    0,
		Message: "success",
		Data:    sample,
	})
}

func (s *Server) syncBalanceSample(w http.ResponseWriter, r *http.Request, siteID string) {
	site, ok, err := s.resolveManagedSite(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	if s.balanceSourceFactory == nil {
		writeError(w, http.StatusInternalServerError, "balance source factory is not configured")
		return
	}
	source := s.balanceSourceFactory(site)
	if source == nil {
		writeError(w, http.StatusInternalServerError, "balance source is not configured")
		return
	}
	raw, err := source.FetchBalanceSample(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	raw.SiteID = siteID
	sample, err := s.store.SaveBalanceSample(r.Context(), raw)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[balanceSampleResponse]{
		Code:    0,
		Message: "success",
		Data:    sample,
	})
}

func (s *Server) createMonitoringPolicy(w http.ResponseWriter, r *http.Request, siteID string) {
	if _, ok, err := s.resolveManagedSite(r.Context(), siteID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	if hasForbiddenSuccessRateKey(body) {
		writeError(w, http.StatusBadRequest, "minimum success rate is not supported; use min_success_model_count")
		return
	}
	var req storage.MonitoringPolicyRecord
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := applyControlPolicyRequestFields(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.SiteID = siteID
	req.ExplicitEmptyFields.ProbeModels = hasExplicitEmptyProbeModels(body)
	req.ConfiguredFields = configuredPolicyFields(body)
	markControlPolicyConfiguredFields(body, &req.ConfiguredFields)
	probeEnabledConfigured := req.ConfiguredFields.Probe.Enabled
	probeEnabledValue := req.Probe.Enabled
	req.Name = strings.TrimSpace(req.Name)
	req.Scope = strings.TrimSpace(req.Scope)
	req.Platform = strings.TrimSpace(req.Platform)
	if req.Scope == "account" && req.AccountID <= 0 {
		writeError(w, http.StatusBadRequest, "account_id is required for account scoped policy")
		return
	}
	if req.Scope == "platform" && req.Platform == "" {
		writeError(w, http.StatusBadRequest, "platform is required for platform scoped policy")
		return
	}
	if err := control.ValidateControlPolicy(control.ControlPolicyFromRecord(req)); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := s.store.SaveMonitoringPolicy(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if probeEnabledConfigured {
		saved.Probe.Enabled = probeEnabledValue
	}
	_, _ = s.store.SaveEvent(r.Context(), storage.EventRecord{
		SiteID:    siteID,
		Level:     "info",
		EventType: "monitoring_policy_saved",
		Title:     "监控策略已保存",
		Message:   "监控与探测配置已更新",
		Payload: map[string]any{
			"policy_id": saved.ID,
			"scope":     saved.Scope,
		},
	})
	writeJSON(w, http.StatusCreated, responseEnvelope[policyResponse]{
		Code:    0,
		Message: "success",
		Data:    saved,
	})
}

func (s *Server) listMonitoringPolicies(w http.ResponseWriter, r *http.Request, siteID string) {
	if _, ok, err := s.resolveManagedSite(r.Context(), siteID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	policies, err := s.store.ListMonitoringPolicies(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[[]policyResponse]{
		Code:    0,
		Message: "success",
		Data:    policies,
	})
}

func (s *Server) resolveMonitoringPolicy(w http.ResponseWriter, r *http.Request, siteID string) {
	if _, ok, err := s.resolveManagedSite(r.Context(), siteID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	policies, err := s.store.ListMonitoringPolicies(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	ctx, err := policyContextFromQuery(r, siteID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	resolved, matched := policyresolver.ResolveMonitoringPolicy(policies, ctx)
	matchedIDs := make([]string, 0, len(matched))
	for _, policy := range matched {
		matchedIDs = append(matchedIDs, policy.ID)
	}
	writeJSON(w, http.StatusOK, responseEnvelope[resolvedPolicyResponse]{
		Code:    0,
		Message: "success",
		Data: resolvedPolicyResponse{
			Policy:           resolved,
			MatchedPolicyIDs: matchedIDs,
		},
	})
}

func (s *Server) createAlertChannel(w http.ResponseWriter, r *http.Request, siteID string) {
	if _, ok, err := s.resolveManagedSite(r.Context(), siteID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	var req struct {
		Name        string         `json:"name"`
		Type        string         `json:"type"`
		EndpointURL string         `json:"endpoint_url"`
		Config      map[string]any `json:"config"`
		Status      string         `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	channel, err := s.store.SaveAlertChannel(r.Context(), storage.AlertChannelRecord{
		SiteID:      siteID,
		Name:        strings.TrimSpace(req.Name),
		Type:        strings.TrimSpace(req.Type),
		EndpointURL: strings.TrimSpace(req.EndpointURL),
		Config:      cloneMap(req.Config),
		Status:      strings.TrimSpace(req.Status),
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, responseEnvelope[alertChannelResponse]{
		Code:    0,
		Message: "success",
		Data:    redactAlertChannel(channel),
	})
}

func (s *Server) listAlertChannels(w http.ResponseWriter, r *http.Request, siteID string) {
	if _, ok, err := s.resolveManagedSite(r.Context(), siteID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	channels, err := s.store.ListAlertChannels(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[[]alertChannelResponse]{
		Code:    0,
		Message: "success",
		Data:    redactAlertChannels(channels),
	})
}

func (s *Server) dispatchAlertEvent(w http.ResponseWriter, r *http.Request, siteID string) {
	if _, ok, err := s.resolveManagedSite(r.Context(), siteID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	var req struct {
		EventID string `json:"event_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	event, ok, err := s.store.GetEvent(r.Context(), strings.TrimSpace(req.EventID))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok || event.SiteID != siteID {
		writeError(w, http.StatusNotFound, "event not found")
		return
	}
	channels, err := s.store.ListAlertChannels(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	results, err := s.deliverEventToAlertChannels(r.Context(), event, channels)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[[]alertDeliveryResponse]{
		Code:    0,
		Message: "success",
		Data:    results,
	})
}

func (s *Server) testAlertChannel(w http.ResponseWriter, r *http.Request, siteID string, channelID string) {
	if _, ok, err := s.resolveManagedSite(r.Context(), siteID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	channels, err := s.store.ListAlertChannels(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var channel storage.AlertChannelRecord
	found := false
	for _, candidate := range channels {
		if candidate.ID == strings.TrimSpace(channelID) {
			channel = candidate
			found = true
			break
		}
	}
	if !found {
		writeError(w, http.StatusNotFound, "alert channel not found")
		return
	}
	eventResult, err := s.store.SaveEvent(r.Context(), storage.EventRecord{
		SiteID:    siteID,
		Level:     "info",
		EventType: "alert_channel_test",
		Title:     "告警渠道测试",
		Message:   "这是一封 Mikiko Pool 告警渠道测试消息",
		CreatedAt: time.Now(),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	results, err := s.deliverEventToAlertChannels(r.Context(), eventResult.Event, []storage.AlertChannelRecord{channel})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[[]alertDeliveryResponse]{
		Code:    0,
		Message: "success",
		Data:    results,
	})
}

func (s *Server) saveAndBroadcastEvent(ctx context.Context, event storage.EventRecord) error {
	result, err := s.store.SaveEvent(ctx, event)
	if err != nil {
		return err
	}
	if !result.Created {
		return nil
	}
	event = result.Event
	channels, err := s.store.ListAlertChannels(ctx, event.SiteID)
	if err != nil {
		return err
	}
	_, err = s.deliverEventToAlertChannels(ctx, event, channels)
	return err
}

func (s *Server) deliverEventToAlertChannels(ctx context.Context, event storage.EventRecord, channels []storage.AlertChannelRecord) ([]alertDeliveryResponse, error) {
	dispatcher := alert.NewDispatcher()
	results := make([]alertDeliveryResponse, 0, len(channels))
	for _, channel := range channels {
		if channel.Status != "active" {
			continue
		}
		result := dispatcher.Deliver(ctx, channel, event)
		results = append(results, result)
		if _, err := s.store.SaveAlertDelivery(ctx, storage.AlertDeliveryRecord{
			SiteID:      event.SiteID,
			EventID:     event.ID,
			ChannelID:   channel.ID,
			ChannelName: channel.Name,
			ChannelType: channel.Type,
			Success:     result.Success,
			StatusCode:  result.StatusCode,
			Error:       result.Error,
		}); err != nil {
			return nil, err
		}
	}
	return results, nil
}

func (s *Server) listAlertDeliveries(w http.ResponseWriter, r *http.Request, siteID string) {
	if _, ok, err := s.resolveManagedSite(r.Context(), siteID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	deliveries, err := s.store.ListAlertDeliveries(r.Context(), siteID, 50)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[[]alertDeliveryRecordResponse]{
		Code:    0,
		Message: "success",
		Data:    deliveries,
	})
}

func (s *Server) applyActuatorPlan(w http.ResponseWriter, r *http.Request, siteID string) {
	site, siteFound, err := s.resolveManagedSite(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !siteFound {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	var req struct {
		PlanID         string `json:"plan_id"`
		Mode           string `json:"mode"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.PlanID) == "" {
		writeError(w, http.StatusBadRequest, "plan_id is required")
		return
	}
	plan, ok, err := s.store.GetDecisionPlan(r.Context(), req.PlanID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok || plan.SiteID != siteID {
		writeError(w, http.StatusNotFound, "decision plan not found")
		return
	}

	var target actuator.Target
	mode := strings.TrimSpace(req.Mode)
	if mode == "" {
		mode = actuator.ModeDryRun
	}
	if mode != actuator.ModeDryRun {
		if s.actuatorTargetFactory == nil {
			writeError(w, http.StatusInternalServerError, "actuator target factory is not configured")
			return
		}
		target = s.actuatorTargetFactory(site)
		if target == nil {
			writeError(w, http.StatusInternalServerError, "actuator target is not configured")
			return
		}
	}
	run, err := actuator.NewService(target, s.store).Apply(r.Context(), actuator.ApplyRequest{
		SiteID:         siteID,
		Plan:           plan,
		Mode:           mode,
		IdempotencyKey: strings.TrimSpace(req.IdempotencyKey),
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	eventType := "actuator_applied"
	if run.Status == actuator.StatusPreviewed {
		eventType = "actuator_previewed"
	}
	if _, err := s.store.SaveEvent(r.Context(), storage.EventRecord{
		SiteID:    siteID,
		Level:     "info",
		EventType: eventType,
		Title:     "执行器运行完成",
		Message:   actionCountMessage(len(run.Results)),
		Payload: map[string]any{
			"run_id":  run.ID,
			"plan_id": run.PlanID,
			"mode":    run.Mode,
			"status":  run.Status,
		},
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[applyResponse]{
		Code:    0,
		Message: "success",
		Data:    run,
	})
}

func (s *Server) rollbackActuatorRun(w http.ResponseWriter, r *http.Request, siteID string) {
	site, siteFound, err := s.resolveManagedSite(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !siteFound {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	var req struct {
		RunID string `json:"run_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.RunID) == "" {
		writeError(w, http.StatusBadRequest, "run_id is required")
		return
	}
	if s.actuatorTargetFactory == nil {
		writeError(w, http.StatusInternalServerError, "actuator target factory is not configured")
		return
	}
	target := s.actuatorTargetFactory(site)
	if target == nil {
		writeError(w, http.StatusInternalServerError, "actuator target is not configured")
		return
	}
	run, err := actuator.NewService(target, s.store).Rollback(r.Context(), actuator.RollbackRequest{
		SiteID: siteID,
		RunID:  strings.TrimSpace(req.RunID),
	})
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.store.SaveEvent(r.Context(), storage.EventRecord{
		SiteID:    siteID,
		Level:     "info",
		EventType: "actuator_rolled_back",
		Title:     "执行器运行已回滚",
		Message:   actionCountMessage(len(run.Results)),
		Payload: map[string]any{
			"run_id":  run.ID,
			"plan_id": run.PlanID,
			"status":  run.Status,
		},
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[applyResponse]{
		Code:    0,
		Message: "success",
		Data:    run,
	})
}

func (s *Server) listActuatorRuns(w http.ResponseWriter, r *http.Request, siteID string) {
	if _, ok, err := s.resolveManagedSite(r.Context(), siteID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid limit")
			return
		}
		limit = parsed
	}
	runs, err := s.store.ListActuatorRuns(r.Context(), siteID, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[[]applyResponse]{
		Code:    0,
		Message: "success",
		Data:    runs,
	})
}

func (s *Server) restoreDueActuatorSchedules(w http.ResponseWriter, r *http.Request, siteID string) {
	site, siteFound, err := s.resolveManagedSite(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !siteFound {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	var req struct {
		Now   string `json:"now"`
		Limit int    `json:"limit"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	var now time.Time
	if strings.TrimSpace(req.Now) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(req.Now))
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid now")
			return
		}
		now = parsed
	}
	if s.actuatorTargetFactory == nil {
		writeError(w, http.StatusInternalServerError, "actuator target factory is not configured")
		return
	}
	target := s.actuatorTargetFactory(site)
	if target == nil {
		writeError(w, http.StatusInternalServerError, "actuator target is not configured")
		return
	}
	run, err := actuator.NewService(target, s.store).ProcessDueRestores(r.Context(), actuator.RestoreRequest{
		SiteID: siteID,
		Now:    now,
		Limit:  req.Limit,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.store.SaveEvent(r.Context(), storage.EventRecord{
		SiteID:    siteID,
		Level:     "info",
		EventType: "actuator_restore_due_processed",
		Title:     "到期恢复任务已处理",
		Message:   actionCountMessage(len(run.Results)),
		Payload: map[string]any{
			"run_id": run.ID,
			"status": run.Status,
		},
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[applyResponse]{
		Code:    0,
		Message: "success",
		Data:    run,
	})
}

func (s *Server) runProbe(w http.ResponseWriter, r *http.Request, siteID string) {
	if _, ok, err := s.resolveManagedSite(r.Context(), siteID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	var req struct {
		AccountID int64  `json:"account_id"`
		Platform  string `json:"platform"`
		BaseURL   string `json:"base_url"`
		APIKey    string `json:"api_key"`
		Model     string `json:"model"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.AccountID <= 0 {
		writeError(w, http.StatusBadRequest, "account_id is required")
		return
	}
	platform := strings.ToLower(strings.TrimSpace(req.Platform))
	if platform == "" {
		platform = "openai_compatible"
	}
	adapter, ok := probeAdapterForPlatform(platform)
	if !ok {
		writeError(w, http.StatusBadRequest, "unsupported probe platform")
		return
	}
	result, err := probe.NewRunner(http.DefaultClient, 10*time.Second).Run(r.Context(), adapter, probe.Target{
		BaseURL: req.BaseURL,
		APIKey:  req.APIKey,
		Model:   req.Model,
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	now := time.Now()
	runResult := probeRunResultFromProbe(req.Model, result)
	runResult.CreatedAt = now
	run := control.AggregateProbeRound([]storage.ProbeRunResultRecord{runResult}, control.ControlPolicy{
		SiteID:                   siteID,
		AccountID:                req.AccountID,
		MinSuccessModelCount:     1,
		MaxModelsPerRound:        1,
		RequestTimeoutMS:         10_000,
		LatencyThresholdMS:       control.DefaultLatencyThresholdMS,
		RecoverySuccessThreshold: control.DefaultRecoverySuccessThreshold,
	})
	run.SiteID = siteID
	run.AccountID = req.AccountID
	run.StartedAt = now
	run.FinishedAt = now
	saved, err := s.store.SaveProbeRun(r.Context(), run)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	response, ok := probeRunToResponse(saved)
	if !ok {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[probeResponse]{
		Code:    0,
		Message: "success",
		Data:    response,
	})
}

func (s *Server) runAccountProbeRound(w http.ResponseWriter, r *http.Request, siteID string, accountID int64) {
	site, ok, err := s.resolveManagedSite(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	var req struct {
		Models   []string `json:"models"`
		BaseURL  string   `json:"base_url"`
		APIKey   string   `json:"api_key"`
		Platform string   `json:"platform"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	account, ok, err := s.findInventoryAccount(r.Context(), siteID, accountID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "account not found")
		return
	}
	policy, matchedPolicyIDs, err := s.resolveControlPolicyForAccount(r.Context(), siteID, account)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	models := selectProbeModels(policy, account, req.Models)
	if len(models) == 0 {
		writeError(w, http.StatusBadRequest, "probe models are required")
		return
	}
	platform := strings.ToLower(strings.TrimSpace(firstNonEmpty(req.Platform, account.Platform, "openai_compatible")))
	adapter, ok := probeAdapterForPlatform(platform)
	if !ok {
		writeError(w, http.StatusBadRequest, "unsupported probe platform")
		return
	}
	baseURL := strings.TrimSpace(firstNonEmpty(req.BaseURL, site.BaseURL))
	apiKey := strings.TrimSpace(firstNonEmpty(req.APIKey, site.AdminToken))
	if baseURL == "" {
		writeError(w, http.StatusBadRequest, "base_url is required")
		return
	}
	if apiKey == "" {
		writeError(w, http.StatusBadRequest, "api_key is required")
		return
	}

	startedAt := time.Now()
	results := make([]storage.ProbeRunResultRecord, 0, len(models))
	runner := probe.NewRunner(http.DefaultClient, time.Duration(policy.RequestTimeoutMS)*time.Millisecond)
	for _, model := range models {
		model = strings.TrimSpace(model)
		if model == "" {
			continue
		}
		result, err := runner.Run(r.Context(), adapter, probe.Target{BaseURL: baseURL, APIKey: apiKey, Model: model})
		if err != nil {
			result = probe.Result{Status: probe.StatusFailed, Message: err.Error()}
		}
		results = append(results, probeRunResultFromProbe(model, result))
	}
	if len(results) == 0 {
		writeError(w, http.StatusBadRequest, "probe models are required")
		return
	}
	run := control.AggregateProbeRound(results, policy)
	run.SiteID = siteID
	run.AccountID = accountID
	if len(matchedPolicyIDs) > 0 {
		run.PolicyID = matchedPolicyIDs[len(matchedPolicyIDs)-1]
	}
	run.StartedAt = startedAt
	run.FinishedAt = time.Now()
	saved, err := s.store.SaveProbeRun(r.Context(), run)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[storage.ProbeRunRecord]{
		Code:    0,
		Message: "success",
		Data:    saved,
	})
}

func (s *Server) runBatchProbe(w http.ResponseWriter, r *http.Request, siteID string) {
	_, siteFound, err := s.resolveManagedSite(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !siteFound {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	if s.secretSealer == nil {
		writeError(w, http.StatusBadRequest, "secret sealer is not configured")
		return
	}
	var req struct {
		Platform    string `json:"platform"`
		BaseURL     string `json:"base_url"`
		Model       string `json:"model"`
		MaxAccounts int    `json:"max_accounts"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	baseURL := strings.TrimSpace(req.BaseURL)
	if baseURL == "" {
		writeError(w, http.StatusBadRequest, "base_url is required")
		return
	}
	platformFilter := strings.ToLower(strings.TrimSpace(req.Platform))
	limit := req.MaxAccounts
	if limit <= 0 {
		limit = 10
	}
	record, ok, err := s.store.GetLatestInventory(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "inventory not found")
		return
	}
	keyByAccount, err := s.linkedPlaintextKeysByAccount(r.Context(), siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	results := []probeResponse{}
	skipped := []string{}
	failedCount := 0
	runner := probe.NewRunner(http.DefaultClient, 10*time.Second)
	for _, account := range record.Inventory.Accounts {
		if len(results) >= limit {
			break
		}
		accountPlatform := strings.ToLower(strings.TrimSpace(account.Platform))
		if platformFilter != "" && accountPlatform != platformFilter {
			continue
		}
		state, hasState, err := s.store.GetAccountControlState(r.Context(), siteID, account.RemoteID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if !hasState || !state.MonitorEnabled {
			continue
		}
		apiKey, hasKey := keyByAccount[account.RemoteID]
		if !hasKey || strings.TrimSpace(apiKey) == "" {
			skipped = append(skipped, fmt.Sprintf("account %d has no linked encrypted upstream key", account.RemoteID))
			continue
		}
		adapter, ok := probeAdapterForPlatform(accountPlatform)
		if !ok {
			skipped = append(skipped, fmt.Sprintf("account %d has unsupported platform %s", account.RemoteID, account.Platform))
			continue
		}
		model := firstNonEmpty(req.Model, firstString(account.AvailableModels), "gpt-4.1-mini")
		result, err := runner.Run(r.Context(), adapter, probe.Target{
			BaseURL: baseURL,
			APIKey:  apiKey,
			Model:   model,
		})
		if err != nil {
			failedCount++
			skipped = append(skipped, fmt.Sprintf("account %d probe error: %v", account.RemoteID, err))
			continue
		}
		policy, _, err := s.resolveControlPolicyForAccount(r.Context(), siteID, account)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		finishedAt := time.Now()
		run := control.AggregateProbeRound([]storage.ProbeRunResultRecord{probeRunResultFromProbe(model, result)}, policy)
		run.SiteID = siteID
		run.AccountID = account.RemoteID
		run.StartedAt = finishedAt
		run.FinishedAt = finishedAt
		saved, err := s.store.SaveProbeRun(r.Context(), run)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if saved.Status != control.ProbeRunStatusPassed {
			failedCount++
		}
		response, ok := probeRunToResponse(saved)
		if ok {
			results = append(results, response)
		}
	}
	response := batchProbeResponse{
		SiteID:       siteID,
		Platform:     platformFilter,
		ProbedCount:  len(results),
		SkippedCount: len(skipped),
		FailedCount:  failedCount,
		Results:      results,
		Skipped:      skipped,
	}
	if _, err := s.store.SaveEvent(r.Context(), storage.EventRecord{
		SiteID:    siteID,
		Level:     "info",
		EventType: "batch_probe_completed",
		Title:     "批量探测完成",
		Message:   fmt.Sprintf("已探测 %d 个账号，跳过 %d 个账号", response.ProbedCount, response.SkippedCount),
		Payload: map[string]any{
			"platform":      platformFilter,
			"probed_count":  response.ProbedCount,
			"skipped_count": response.SkippedCount,
			"failed_count":  response.FailedCount,
		},
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, responseEnvelope[batchProbeResponse]{
		Code:    0,
		Message: "success",
		Data:    response,
	})
}

func (s *Server) linkedPlaintextKeysByAccount(ctx context.Context, siteID string) (map[int64]string, error) {
	keys, err := s.store.ListUpstreamKeys(ctx, siteID)
	if err != nil {
		return nil, err
	}
	out := map[int64]string{}
	for _, key := range keys {
		if strings.TrimSpace(key.KeyPlaintextEncrypted) == "" {
			continue
		}
		plaintext, err := s.secretSealer.Open(key.KeyPlaintextEncrypted)
		if err != nil {
			continue
		}
		links, err := s.store.ListUpstreamKeyAccountLinks(ctx, siteID, key.ID)
		if err != nil {
			return nil, err
		}
		for _, link := range links {
			if _, exists := out[link.AccountID]; !exists {
				out[link.AccountID] = plaintext
			}
		}
	}
	return out, nil
}

func (s *Server) latestProbeResponse(ctx context.Context, siteID string, accountID int64) *probeResponse {
	run, ok, err := s.store.GetLatestProbeRun(ctx, siteID, accountID)
	if err != nil || !ok {
		return nil
	}
	out, ok := probeRunToResponse(run)
	if !ok {
		return nil
	}
	return &out
}

func probeRunToResponse(run storage.ProbeRunRecord) (probeResponse, bool) {
	if len(run.Results) == 0 {
		return probeResponse{}, false
	}
	result := run.Results[0]
	checkedAt := run.FinishedAt
	if checkedAt.IsZero() {
		checkedAt = run.StartedAt
	}
	if checkedAt.IsZero() {
		checkedAt = run.CreatedAt
	}
	return probeResponse{
		AccountID:  run.AccountID,
		Model:      result.Model,
		Status:     probeStatusFromRunResult(result.Status),
		StatusCode: result.StatusCode,
		Message:    result.Message,
		LatencyMS:  result.LatencyMS,
		TTFTMS:     result.TTFTMS,
		CheckedAt:  checkedAt.Format("2006-01-02T15:04:05Z07:00"),
	}, true
}

func (s *Server) fetchHealthSignals(ctx context.Context, site domain.Site, accounts []domain.AccountMirror) map[int64]health.Signals {
	if s.signalSourceFactory == nil {
		return map[int64]health.Signals{}
	}
	if len(accounts) == 0 {
		return map[int64]health.Signals{}
	}
	source := s.signalSourceFactory(site)
	if source == nil {
		return map[int64]health.Signals{}
	}
	accountIDs := make([]int64, 0, len(accounts))
	for _, account := range accounts {
		accountIDs = append(accountIDs, account.RemoteID)
	}
	now := time.Now()
	signalCtx := ctx
	cancel := func() {}
	if s.healthSignalTimeout > 0 {
		signalCtx, cancel = context.WithTimeout(ctx, s.healthSignalTimeout)
	}
	defer cancel()
	signals, err := source.FetchPassiveSignals(signalCtx, health.PassiveSignalQuery{
		AccountIDs: accountIDs,
		StartTime:  now.Add(-s.passiveWindow(ctx, site.ID)),
		EndTime:    now,
	})
	if err != nil {
		return map[int64]health.Signals{}
	}
	if signals == nil {
		return map[int64]health.Signals{}
	}
	return signals
}

func (s *Server) passiveWindow(ctx context.Context, siteID string) time.Duration {
	if s == nil || s.store == nil {
		return 5 * time.Minute
	}
	policies, err := s.store.ListMonitoringPolicies(ctx, siteID)
	if err != nil {
		return 5 * time.Minute
	}
	resolved, matched := policyresolver.ResolveMonitoringPolicy(policies, policyresolver.Context{SiteID: siteID})
	if len(matched) == 0 || resolved.PassiveDetection.WindowSeconds <= 0 {
		return 5 * time.Minute
	}
	return time.Duration(resolved.PassiveDetection.WindowSeconds) * time.Second
}

func defaultHealthPolicy() health.Policy {
	return health.Policy{
		MinPassiveSamples:      10,
		MaxLatencyMS:           10000,
		MaxTTFTMS:              10000,
		IdleProbeAfter:         30 * time.Minute,
		ScoreDecayWhenNoSample: true,
		ProbeEnabled:           true,
	}
}

func (s *Server) healthPolicyForSite(ctx context.Context, siteID string) health.Policy {
	out := defaultHealthPolicy()
	if s == nil || s.store == nil {
		return out
	}
	policies, err := s.store.ListMonitoringPolicies(ctx, siteID)
	if err != nil {
		return out
	}
	resolved, matched := policyresolver.ResolveMonitoringPolicy(policies, policyresolver.Context{SiteID: siteID})
	if len(matched) == 0 {
		return out
	}
	if resolved.PassiveDetection.MinSamples > 0 {
		out.MinPassiveSamples = resolved.PassiveDetection.MinSamples
	}
	if resolved.PassiveDetection.ScoreDecayWhenNoSamples {
		out.ScoreDecayWhenNoSample = true
	}
	out.ProbeEnabled = resolved.Probe.Enabled
	if resolved.Probe.IdleProbeAfterSeconds > 0 {
		out.IdleProbeAfter = time.Duration(resolved.Probe.IdleProbeAfterSeconds) * time.Second
	}
	if resolved.RecoveryConditions.MaxLatencyMS > 0 {
		out.MaxLatencyMS = resolved.RecoveryConditions.MaxLatencyMS
	}
	if resolved.RecoveryConditions.MaxTTFTMS > 0 {
		out.MaxTTFTMS = resolved.RecoveryConditions.MaxTTFTMS
	}
	return out
}

func decisionPlanToRecord(plan decision.Plan) storage.DecisionPlanRecord {
	actions := make([]storage.DecisionActionRecord, 0, len(plan.Actions))
	for _, action := range plan.Actions {
		actions = append(actions, storage.DecisionActionRecord{
			AccountID:       action.AccountID,
			AccountName:     action.AccountName,
			Platform:        action.Platform,
			ActionType:      action.ActionType,
			Reason:          action.Reason,
			CurrentPriority: action.CurrentPriority,
			TargetPriority:  action.TargetPriority,
			TTLSeconds:      action.TTLSeconds,
			Signals:         append([]string(nil), action.Signals...),
		})
	}
	return storage.DecisionPlanRecord{
		SiteID:    plan.SiteID,
		Mode:      plan.Mode,
		CreatedAt: plan.CreatedAt,
		Actions:   actions,
	}
}

func (s *Server) accountCostMap(ctx context.Context, siteID string, accounts []domain.AccountMirror) map[int64]float64 {
	keys, err := s.store.ListUpstreamKeys(ctx, siteID)
	if err != nil || len(keys) == 0 {
		return nil
	}
	costByGroup := map[int64]float64{}
	for _, key := range keys {
		if key.GroupID <= 0 || key.CostCNYPerUSD <= 0 {
			continue
		}
		current, ok := costByGroup[key.GroupID]
		if !ok || key.CostCNYPerUSD < current {
			costByGroup[key.GroupID] = key.CostCNYPerUSD
		}
	}
	out := map[int64]float64{}
	for _, account := range accounts {
		for _, groupID := range account.GroupIDs {
			cost, ok := costByGroup[groupID]
			if !ok {
				continue
			}
			current, exists := out[account.RemoteID]
			if !exists || cost < current {
				out[account.RemoteID] = cost
			}
		}
	}
	return out
}

func (s *Server) decisionPolicyForRun(ctx context.Context, siteID string, requestedMode string, requestedBuckets []int) decision.Policy {
	out := decision.DefaultPolicy()
	policies, err := s.store.ListMonitoringPolicies(ctx, siteID)
	if err == nil && len(policies) > 0 {
		resolved, _ := policyresolver.ResolveMonitoringPolicy(policies, policyresolver.Context{SiteID: siteID})
		if strings.TrimSpace(resolved.Mode) != "" {
			out.Mode = strings.TrimSpace(resolved.Mode)
		}
		if len(resolved.HealthyPriorityBuckets) > 0 {
			out.HealthyPriorityBuckets = append([]int(nil), resolved.HealthyPriorityBuckets...)
		}
	}
	if strings.TrimSpace(requestedMode) != "" {
		out.Mode = strings.TrimSpace(requestedMode)
	}
	if len(requestedBuckets) > 0 {
		out.HealthyPriorityBuckets = append([]int(nil), requestedBuckets...)
	}
	return out
}

func actionCountMessage(count int) string {
	return fmt.Sprintf("已生成 %d 个调度动作", count)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func firstString(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func floatEqual(left float64, right float64) bool {
	return math.Abs(left-right) < 0.000000001
}

func hasForbiddenSuccessRateKey(body []byte) bool {
	var root any
	if err := json.Unmarshal(body, &root); err != nil {
		return false
	}
	return containsJSONKey(root, "min_success_rate") || containsJSONKey(root, "min_model_success_rate")
}

func containsJSONKey(value any, key string) bool {
	switch typed := value.(type) {
	case map[string]any:
		for currentKey, currentValue := range typed {
			if currentKey == key {
				return true
			}
			if containsJSONKey(currentValue, key) {
				return true
			}
		}
	case []any:
		for _, item := range typed {
			if containsJSONKey(item, key) {
				return true
			}
		}
	}
	return false
}

func applyControlPolicyRequestFields(body []byte, policy *storage.MonitoringPolicyRecord) error {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(body, &root); err != nil {
		return err
	}
	assignIntRaw(root, "check_interval_seconds", &policy.CheckIntervalSeconds)
	assignIntRaw(root, "recovery_check_interval_seconds", &policy.RecoveryCheckIntervalSeconds)
	assignIntRaw(root, "failure_threshold", &policy.FailureConditions.ProbeConsecutiveFailures)
	assignIntRaw(root, "temporary_disable_after_failures", &policy.TemporaryDisableAfterFailures)
	assignIntRaw(root, "temporary_disable_after_failures", &policy.FailureAction.MaxRepeatedEjectionsBeforeDisable)
	assignIntRaw(root, "temporary_disable_duration_seconds", &policy.TemporaryDisableDurationSeconds)
	assignIntRaw(root, "max_models_per_round", &policy.Probe.MaxModelsPerRound)
	assignIntRaw(root, "min_success_model_count", &policy.MinSuccessModelCount)
	assignIntRaw(root, "request_timeout_ms", &policy.Probe.TimeoutMS)
	assignIntRaw(root, "latency_threshold_ms", &policy.LatencyThresholdMS)
	assignIntRaw(root, "latency_threshold_ms", &policy.RecoveryConditions.MaxLatencyMS)
	assignIntRaw(root, "recovery_success_threshold", &policy.RecoveryConditions.SuccessThreshold)
	if raw, ok := root["models"]; ok {
		var models []string
		if err := json.Unmarshal(raw, &models); err != nil {
			return fmt.Errorf("models must be an array of strings")
		}
		policy.Probe.Models = models
		if len(models) == 0 {
			policy.ExplicitEmptyFields.ProbeModels = true
		}
	}
	return nil
}

func assignIntRaw(root map[string]json.RawMessage, key string, target *int) {
	raw, ok := root[key]
	if !ok {
		return
	}
	var value int
	if err := json.Unmarshal(raw, &value); err != nil {
		return
	}
	*target = value
}

func markControlPolicyConfiguredFields(body []byte, fields *storage.MonitoringPolicyConfigured) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(body, &root); err != nil {
		return
	}
	if hasJSONKey(root, "models") {
		fields.Probe.Models = true
	}
	if hasJSONKey(root, "max_models_per_round") {
		fields.Probe.MaxModelsPerRound = true
	}
	if hasJSONKey(root, "request_timeout_ms") {
		fields.Probe.TimeoutMS = true
	}
	if hasJSONKey(root, "failure_threshold") {
		fields.FailureConditions.ProbeConsecutiveFailures = true
	}
	if hasJSONKey(root, "recovery_success_threshold") {
		fields.RecoveryConditions.SuccessThreshold = true
	}
	if hasJSONKey(root, "latency_threshold_ms") {
		fields.RecoveryConditions.MaxLatencyMS = true
	}
}

func redactAlertChannels(channels []storage.AlertChannelRecord) []storage.AlertChannelRecord {
	out := make([]storage.AlertChannelRecord, 0, len(channels))
	for _, channel := range channels {
		out = append(out, redactAlertChannel(channel))
	}
	return out
}

func redactAlertChannel(channel storage.AlertChannelRecord) storage.AlertChannelRecord {
	if channel.Type != alert.ChannelTypeSMTP {
		return channel
	}
	cfg := cloneMap(channel.Config)
	if strings.TrimSpace(fmt.Sprint(cfg["password"])) != "" {
		cfg["password_configured"] = true
	}
	delete(cfg, "password")
	channel.Config = cfg
	return channel
}

func cloneMap(input map[string]any) map[string]any {
	if input == nil {
		return nil
	}
	out := make(map[string]any, len(input))
	for key, value := range input {
		out[key] = value
	}
	return out
}

func hasExplicitEmptyProbeModels(body []byte) bool {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(body, &root); err != nil {
		return false
	}
	if rawModels, ok := root["models"]; ok {
		var models []string
		if err := json.Unmarshal(rawModels, &models); err != nil {
			return false
		}
		return len(models) == 0
	}
	rawProbe, ok := root["probe"]
	if !ok {
		return false
	}
	var probeMap map[string]json.RawMessage
	if err := json.Unmarshal(rawProbe, &probeMap); err != nil {
		return false
	}
	rawModels, ok := probeMap["models"]
	if !ok {
		return false
	}
	var models []string
	if err := json.Unmarshal(rawModels, &models); err != nil {
		return false
	}
	return len(models) == 0
}

func configuredPolicyFields(body []byte) storage.MonitoringPolicyConfigured {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(body, &root); err != nil {
		return storage.MonitoringPolicyConfigured{}
	}
	out := storage.MonitoringPolicyConfigured{
		Mode:                   hasJSONKey(root, "mode"),
		HealthyPriorityBuckets: hasJSONKey(root, "healthy_priority_buckets"),
	}
	if raw, ok := root["passive_detection"]; ok {
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(raw, &fields)
		out.PassiveDetection = storage.PassiveDetectionConfiguredFields{
			Enabled:                        hasJSONKey(fields, "enabled"),
			WindowSeconds:                  hasJSONKey(fields, "window_seconds"),
			MinSamples:                     hasJSONKey(fields, "min_samples"),
			PreferPassiveWhenSamplesEnough: hasJSONKey(fields, "prefer_passive_when_samples_enough"),
			ScoreDecayWhenNoSamples:        hasJSONKey(fields, "score_decay_when_no_samples"),
		}
	}
	if raw, ok := root["probe"]; ok {
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(raw, &fields)
		out.Probe = storage.ProbeConfiguredFields{
			Enabled:                      hasJSONKey(fields, "enabled"),
			Strategy:                     hasJSONKey(fields, "strategy"),
			IdleProbeAfterSeconds:        hasJSONKey(fields, "idle_probe_after_seconds"),
			IdleProbeIntervalSeconds:     hasJSONKey(fields, "idle_probe_interval_seconds"),
			RecoveryProbeIntervalSeconds: hasJSONKey(fields, "recovery_probe_interval_seconds"),
			JitterSeconds:                hasJSONKey(fields, "jitter_seconds"),
			Adapter:                      hasJSONKey(fields, "adapter"),
			APIMode:                      hasJSONKey(fields, "api_mode"),
			Models:                       hasJSONKey(fields, "models"),
			TimeoutMS:                    hasJSONKey(fields, "timeout_ms"),
			TTFTTimeoutMS:                hasJSONKey(fields, "ttft_timeout_ms"),
			MaxModelsPerRound:            hasJSONKey(fields, "max_models_per_round"),
		}
	}
	if raw, ok := root["failure_conditions"]; ok {
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(raw, &fields)
		out.FailureConditions = storage.FailureConditionsConfiguredFields{
			Operator:                  hasJSONKey(fields, "operator"),
			ProbeConsecutiveFailures:  hasJSONKey(fields, "probe_consecutive_failures"),
			ProbeFailureStatusCodes:   hasJSONKey(fields, "probe_failure_status_codes"),
			PassiveErrorWindowSeconds: hasJSONKey(fields, "passive_error_window_seconds"),
			PassiveErrorStatusCodes:   hasJSONKey(fields, "passive_error_status_codes"),
			PassiveErrorThreshold:     hasJSONKey(fields, "passive_error_threshold"),
		}
	}
	if raw, ok := root["failure_action"]; ok {
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(raw, &fields)
		out.FailureAction = storage.FailureActionConfiguredFields{
			Type:                              hasJSONKey(fields, "type"),
			DurationSeconds:                   hasJSONKey(fields, "duration_seconds"),
			PriorityDelta:                     hasJSONKey(fields, "priority_delta"),
			MaxRepeatedEjectionsBeforeDisable: hasJSONKey(fields, "max_repeated_ejections_before_disable"),
		}
	}
	if raw, ok := root["recovery_conditions"]; ok {
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(raw, &fields)
		out.RecoveryConditions = storage.RecoveryConditionsConfiguredFields{
			SuccessThreshold:    hasJSONKey(fields, "success_threshold"),
			MinSuccessModels:    hasJSONKey(fields, "min_success_models"),
			MinModelSuccessRate: hasJSONKey(fields, "min_model_success_rate"),
			MaxLatencyMS:        hasJSONKey(fields, "max_latency_ms"),
			MaxTTFTMS:           hasJSONKey(fields, "max_ttft_ms"),
		}
	}
	if raw, ok := root["recovery_action"]; ok {
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(raw, &fields)
		out.RecoveryAction = storage.RecoveryActionConfiguredFields{
			ClearError:      hasJSONKey(fields, "clear_error"),
			ClearRateLimit:  hasJSONKey(fields, "clear_rate_limit"),
			SetSchedulable:  hasJSONKey(fields, "set_schedulable"),
			RestorePriority: hasJSONKey(fields, "restore_priority"),
		}
	}
	return out
}

func hasJSONKey(fields map[string]json.RawMessage, key string) bool {
	if fields == nil {
		return false
	}
	_, ok := fields[key]
	return ok
}

func policyContextFromQuery(r *http.Request, siteID string) (policyresolver.Context, error) {
	query := r.URL.Query()
	ctx := policyresolver.Context{
		SiteID:   siteID,
		Platform: strings.TrimSpace(query.Get("platform")),
	}
	if accountIDRaw := strings.TrimSpace(query.Get("account_id")); accountIDRaw != "" {
		accountID, err := strconv.ParseInt(accountIDRaw, 10, 64)
		if err != nil || accountID <= 0 {
			return policyresolver.Context{}, fmt.Errorf("invalid account_id")
		}
		ctx.AccountID = accountID
	}
	groupValues := query["group_id"]
	groupValues = append(groupValues, query["group_ids"]...)
	for _, raw := range groupValues {
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			groupID, err := strconv.ParseInt(part, 10, 64)
			if err != nil || groupID <= 0 {
				return policyresolver.Context{}, fmt.Errorf("invalid group_id")
			}
			ctx.GroupIDs = append(ctx.GroupIDs, groupID)
		}
	}
	return ctx, nil
}

func parseSiteAction(path string) (siteID string, action string, ok bool) {
	trimmed := strings.TrimPrefix(path, "/api/sites/")
	parts := strings.Split(strings.Trim(trimmed, "/"), "/")
	if len(parts) < 1 || parts[0] == "" {
		return "", "", false
	}
	if len(parts) == 1 {
		return parts[0], "", true
	}
	return parts[0], strings.Join(parts[1:], "/"), true
}

func accountIDFromAccountProbeAction(action string) (int64, error) {
	parts := strings.Split(strings.Trim(action, "/"), "/")
	if len(parts) != 3 || parts[0] != "accounts" || parts[2] != "probe" {
		return 0, fmt.Errorf("invalid account probe path")
	}
	accountID, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || accountID <= 0 {
		return 0, fmt.Errorf("invalid account ID")
	}
	return accountID, nil
}

func probeAdapterForPlatform(platform string) (probe.Adapter, bool) {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "", "openai", "openai_compatible":
		return probe.OpenAICompatibleAdapter{}, true
	case "anthropic", "claude":
		return probe.AnthropicAdapter{}, true
	case "gemini":
		return probe.GeminiAdapter{}, true
	default:
		return nil, false
	}
}

func secretPrefixSuffix(value string) (string, string) {
	if len(value) <= 8 {
		return value, ""
	}
	return value[:4], value[len(value)-4:]
}

func siteToResponse(site domain.Site) siteResponse {
	return siteResponse{
		ID:                   site.ID,
		Name:                 site.Name,
		BaseURL:              site.BaseURL,
		AdminTokenConfigured: strings.TrimSpace(site.AdminToken) != "",
		Role:                 site.Role,
		Status:               site.Status,
		LastSyncAt:           formatTimePtr(site.LastSyncAt),
	}
}

func formatTimePtr(value *time.Time) *string {
	if value == nil {
		return nil
	}
	formatted := value.Format(time.RFC3339)
	return &formatted
}

func parseOptionalTime(value *string) *time.Time {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}
	parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(*value))
	if err != nil {
		return nil
	}
	return &parsed
}

func writeError(w http.ResponseWriter, status int, message string) {
	if message == "" {
		message = http.StatusText(status)
	}
	writeJSON(w, status, responseEnvelope[struct{}]{
		Code:    status,
		Message: message,
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil && !errors.Is(err, http.ErrHandlerTimeout) {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func applyCORSHeaders(w http.ResponseWriter, r *http.Request) {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return
	}
	header := w.Header()
	header.Set("Access-Control-Allow-Origin", origin)
	header.Set("Vary", "Origin")
	header.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
	header.Set("Access-Control-Allow-Headers", "X-Admin-Password, Content-Type")
	header.Set("Access-Control-Max-Age", "86400")
}
