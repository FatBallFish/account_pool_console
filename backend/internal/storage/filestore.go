package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/health"
	"github.com/FatBallFish/account_pool_console/backend/internal/probe"
)

type FileStore struct {
	path string
	mu   sync.Mutex
}

type InventoryRecord struct {
	SiteID    string           `json:"site_id"`
	SyncedAt  time.Time        `json:"synced_at"`
	Inventory domain.Inventory `json:"inventory"`
}

type OverviewSnapshotRecord struct {
	SiteID       string    `json:"site_id"`
	GeneratedAt  time.Time `json:"generated_at"`
	AccountCount int       `json:"account_count"`
	ErrorRate    float64   `json:"error_rate"`
}

type AccountHealthSnapshotRecord struct {
	SiteID      string                  `json:"site_id"`
	GeneratedAt time.Time               `json:"generated_at"`
	Accounts    []AccountHealthSnapshot `json:"accounts"`
}

type AccountHealthSnapshot struct {
	AccountID      int64                   `json:"account_id"`
	Name           string                  `json:"name"`
	Email          string                  `json:"email,omitempty"`
	Platform       string                  `json:"platform"`
	AuthType       string                  `json:"auth_type"`
	Status         string                  `json:"status,omitempty"`
	Schedulable    bool                    `json:"schedulable"`
	Score          float64                 `json:"score"`
	HealthState    string                  `json:"health_state"`
	Source         string                  `json:"source,omitempty"`
	Groups         []AccountGroupRef       `json:"groups,omitempty"`
	Deductions     []health.ScoreDeduction `json:"deductions,omitempty"`
	Connectivity   []ConnectivityBucket    `json:"connectivity,omitempty"`
	LastSampleAt   *time.Time              `json:"last_sample_at,omitempty"`
	LastProbeAt    *time.Time              `json:"last_probe_at,omitempty"`
	ProbeCandidate bool                    `json:"probe_candidate,omitempty"`
	ProbeReason    string                  `json:"probe_reason,omitempty"`
	CostCNYPerUSD  float64                 `json:"cost_cny_per_usd,omitempty"`
}

type AccountGroupRef struct {
	GroupID   int64  `json:"group_id"`
	GroupName string `json:"group_name"`
}

type ConnectivityBucket struct {
	BucketStart  time.Time `json:"bucket_start"`
	Status       string    `json:"status"`
	SuccessCount int       `json:"success_count"`
	ErrorCount   int       `json:"error_count"`
	ProbeCount   int       `json:"probe_count,omitempty"`
	LatencyMS    int       `json:"latency_ms,omitempty"`
}

type GroupHealthSnapshotRecord struct {
	SiteID      string                `json:"site_id"`
	GeneratedAt time.Time             `json:"generated_at"`
	Groups      []GroupHealthSnapshot `json:"groups"`
}

type GroupHealthSnapshot struct {
	GroupID        int64          `json:"group_id"`
	GroupName      string         `json:"group_name"`
	Platform       string         `json:"platform,omitempty"`
	Score          float64        `json:"score"`
	ErrorRate      float64        `json:"error_rate"`
	Concurrency    int            `json:"concurrency"`
	AccountCount   int            `json:"account_count"`
	AbnormalCount  int            `json:"abnormal_count"`
	AuthTypeCounts map[string]int `json:"auth_type_counts,omitempty"`
}

type ProbeRecord struct {
	SiteID    string       `json:"site_id"`
	AccountID int64        `json:"account_id"`
	Model     string       `json:"model"`
	CheckedAt time.Time    `json:"checked_at"`
	Result    probe.Result `json:"result"`
}

type ProbeRunRecord struct {
	ID                   string                 `json:"id"`
	SiteID               string                 `json:"site_id"`
	AccountID            int64                  `json:"account_id"`
	PolicyID             string                 `json:"policy_id,omitempty"`
	Status               string                 `json:"status"`
	SuccessCount         int                    `json:"success_count"`
	FailureCount         int                    `json:"failure_count"`
	RequiredSuccessCount int                    `json:"required_success_count"`
	LatencyThresholdMS   int                    `json:"latency_threshold_ms"`
	Results              []ProbeRunResultRecord `json:"results"`
	StartedAt            time.Time              `json:"started_at"`
	FinishedAt           time.Time              `json:"finished_at"`
	CreatedAt            time.Time              `json:"created_at"`
}

type ProbeRunResultRecord struct {
	ID         string    `json:"id,omitempty"`
	ProbeRunID string    `json:"probe_run_id,omitempty"`
	Model      string    `json:"model"`
	Status     string    `json:"status"`
	StatusCode int       `json:"status_code,omitempty"`
	LatencyMS  int       `json:"latency_ms"`
	TTFTMS     int       `json:"ttft_ms,omitempty"`
	Message    string    `json:"message,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

type DecisionPlanRecord struct {
	ID        string                 `json:"id"`
	SiteID    string                 `json:"site_id"`
	Mode      string                 `json:"mode"`
	CreatedAt time.Time              `json:"created_at"`
	Actions   []DecisionActionRecord `json:"actions"`
}

type DecisionActionRecord struct {
	AccountID       int64    `json:"account_id"`
	AccountName     string   `json:"account_name"`
	Platform        string   `json:"platform"`
	ActionType      string   `json:"action_type"`
	Reason          string   `json:"reason"`
	CurrentPriority int      `json:"current_priority"`
	TargetPriority  int      `json:"target_priority"`
	TTLSeconds      int      `json:"ttl_seconds,omitempty"`
	Signals         []string `json:"signals,omitempty"`
}

type EventRecord struct {
	ID              string         `json:"id"`
	SiteID          string         `json:"site_id"`
	AccountID       int64          `json:"account_id,omitempty"`
	Level           string         `json:"level"`
	EventType       string         `json:"event_type"`
	Title           string         `json:"title"`
	Message         string         `json:"message,omitempty"`
	Payload         map[string]any `json:"payload,omitempty"`
	SuppressedCount int            `json:"suppressed_count,omitempty"`
	LastSeenAt      time.Time      `json:"last_seen_at,omitempty"`
	CreatedAt       time.Time      `json:"created_at"`
}

type SaveEventResult struct {
	Event   EventRecord `json:"event"`
	Created bool        `json:"created"`
}

type AlertChannelRecord struct {
	ID          string         `json:"id"`
	SiteID      string         `json:"site_id"`
	Name        string         `json:"name"`
	Type        string         `json:"type"`
	EndpointURL string         `json:"endpoint_url,omitempty"`
	Config      map[string]any `json:"config,omitempty"`
	Status      string         `json:"status"`
	CreatedAt   time.Time      `json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
}

type AlertDeliveryRecord struct {
	ID          string    `json:"id"`
	SiteID      string    `json:"site_id"`
	EventID     string    `json:"event_id"`
	ChannelID   string    `json:"channel_id"`
	ChannelName string    `json:"channel_name,omitempty"`
	ChannelType string    `json:"channel_type"`
	Success     bool      `json:"success"`
	StatusCode  int       `json:"status_code,omitempty"`
	Error       string    `json:"error,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

type ActuatorRunRecord struct {
	ID             string                 `json:"id"`
	SiteID         string                 `json:"site_id"`
	PlanID         string                 `json:"plan_id"`
	Mode           string                 `json:"mode"`
	Status         string                 `json:"status"`
	IdempotencyKey string                 `json:"idempotency_key"`
	Results        []ActuatorActionResult `json:"results"`
	ErrorMessage   string                 `json:"error_message,omitempty"`
	CreatedAt      time.Time              `json:"created_at"`
}

type ActuatorActionResult struct {
	AccountID  int64                   `json:"account_id"`
	ActionType string                  `json:"action_type"`
	Before     ActuatorAccountSnapshot `json:"before"`
	After      ActuatorAccountSnapshot `json:"after"`
	Applied    bool                    `json:"applied"`
	Error      string                  `json:"error,omitempty"`
}

type ActuatorAccountSnapshot struct {
	Priority    int     `json:"priority"`
	Status      *string `json:"status,omitempty"`
	Schedulable *bool   `json:"schedulable,omitempty"`
}

const (
	RestoreStatusPending  = "pending"
	RestoreStatusRestored = "restored"
	RestoreStatusFailed   = "failed"
)

type RestoreScheduleRecord struct {
	ID                 string    `json:"id"`
	SiteID             string    `json:"site_id"`
	RunID              string    `json:"run_id"`
	AccountID          int64     `json:"account_id"`
	RestorePriority    int       `json:"restore_priority"`
	RestoreStatus      *string   `json:"restore_status,omitempty"`
	RestoreSchedulable *bool     `json:"restore_schedulable,omitempty"`
	RestoreAt          time.Time `json:"restore_at"`
	Status             string    `json:"status"`
	Message            string    `json:"message,omitempty"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

type AccountControlStateRecord struct {
	ID                   string     `json:"id"`
	SiteID               string     `json:"site_id"`
	AccountID            int64      `json:"account_id"`
	MonitorEnabled       bool       `json:"monitor_enabled"`
	Managed              bool       `json:"managed"`
	ManualPaused         bool       `json:"manual_paused"`
	ControlState         string     `json:"control_state"`
	PolicyID             string     `json:"policy_id,omitempty"`
	ConsecutiveFailures  int        `json:"consecutive_failures"`
	ConsecutiveSuccesses int        `json:"consecutive_successes"`
	LastProbeAt          *time.Time `json:"last_probe_at,omitempty"`
	LastPassiveSeenAt    *time.Time `json:"last_passive_seen_at,omitempty"`
	LastFailureAt        *time.Time `json:"last_failure_at,omitempty"`
	LastSuccessAt        *time.Time `json:"last_success_at,omitempty"`
	EjectedUntil         *time.Time `json:"ejected_until,omitempty"`
	DisabledUntil        *time.Time `json:"disabled_until,omitempty"`
	LastActionRunID      string     `json:"last_action_run_id,omitempty"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

type UpstreamKeyRecord struct {
	ID                      string    `json:"id"`
	SiteID                  string    `json:"site_id"`
	Name                    string    `json:"name"`
	Platform                string    `json:"platform"`
	GroupID                 int64     `json:"group_id"`
	GroupName               string    `json:"group_name"`
	GroupRateMultiplier     float64   `json:"group_rate_multiplier"`
	RechargeRatioCNYPerUSDT float64   `json:"recharge_ratio_cny_per_usdt"`
	CostCNYPerUSD           float64   `json:"cost_cny_per_usd"`
	KeyPrefix               string    `json:"key_prefix,omitempty"`
	KeySuffix               string    `json:"key_suffix,omitempty"`
	KeyPlaintextEncrypted   string    `json:"key_plaintext_encrypted,omitempty"`
	Source                  string    `json:"source"`
	Status                  string    `json:"status"`
	CreatedAt               time.Time `json:"created_at"`
	UpdatedAt               time.Time `json:"updated_at"`
}

type UpstreamKeyAccountLinkRecord struct {
	ID            string    `json:"id"`
	SiteID        string    `json:"site_id"`
	UpstreamKeyID string    `json:"upstream_key_id"`
	AccountID     int64     `json:"account_id"`
	AccountName   string    `json:"account_name,omitempty"`
	Status        string    `json:"status"`
	LastSyncedAt  time.Time `json:"last_synced_at,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type CostSnapshotRecord struct {
	ID            string    `json:"id"`
	SiteID        string    `json:"site_id"`
	UpstreamKeyID string    `json:"upstream_key_id"`
	CostCNYPerUSD float64   `json:"cost_cny_per_usd"`
	Reason        string    `json:"reason"`
	CreatedAt     time.Time `json:"created_at"`
}

type BalanceSampleRecord struct {
	ID              string    `json:"id"`
	SiteID          string    `json:"site_id"`
	AvailableCredit float64   `json:"available_credit"`
	Source          string    `json:"source"`
	BurnRate1H      float64   `json:"burn_rate_1h"`
	BurnRate6H      float64   `json:"burn_rate_6h"`
	BurnRate24H     float64   `json:"burn_rate_24h"`
	BurnRatePerHour float64   `json:"burn_rate_per_hour"`
	ETAHours        float64   `json:"eta_hours"`
	Level           string    `json:"level"`
	CreatedAt       time.Time `json:"created_at"`
}

type MonitoringPolicyRecord struct {
	ID                              string                        `json:"id"`
	SiteID                          string                        `json:"site_id"`
	Name                            string                        `json:"name"`
	Scope                           string                        `json:"scope"`
	Platform                        string                        `json:"platform,omitempty"`
	GroupID                         int64                         `json:"group_id,omitempty"`
	AccountID                       int64                         `json:"account_id,omitempty"`
	Mode                            string                        `json:"mode"`
	HealthyPriorityBuckets          []int                         `json:"healthy_priority_buckets,omitempty"`
	CheckIntervalSeconds            int                           `json:"check_interval_seconds,omitempty"`
	RecoveryCheckIntervalSeconds    int                           `json:"recovery_check_interval_seconds,omitempty"`
	MinSuccessModelCount            int                           `json:"min_success_model_count,omitempty"`
	LatencyThresholdMS              int                           `json:"latency_threshold_ms,omitempty"`
	TemporaryDisableAfterFailures   int                           `json:"temporary_disable_after_failures,omitempty"`
	TemporaryDisableDurationSeconds int                           `json:"temporary_disable_duration_seconds,omitempty"`
	PassiveDetection                PassiveDetectionPolicy        `json:"passive_detection"`
	Probe                           ProbePolicy                   `json:"probe"`
	FailureConditions               FailureConditionsPolicy       `json:"failure_conditions"`
	FailureAction                   FailureActionPolicy           `json:"failure_action"`
	RecoveryConditions              RecoveryConditionsPolicy      `json:"recovery_conditions"`
	RecoveryAction                  RecoveryActionPolicy          `json:"recovery_action"`
	ExplicitEmptyFields             MonitoringPolicyExplicitEmpty `json:"-"`
	ConfiguredFields                MonitoringPolicyConfigured    `json:"configured_fields,omitempty"`
	CreatedAt                       time.Time                     `json:"created_at"`
	UpdatedAt                       time.Time                     `json:"updated_at"`
}

type MonitoringPolicyExplicitEmpty struct {
	ProbeModels bool
}

type MonitoringPolicyConfigured struct {
	Mode                   bool                               `json:"mode,omitempty"`
	HealthyPriorityBuckets bool                               `json:"healthy_priority_buckets,omitempty"`
	PassiveDetection       PassiveDetectionConfiguredFields   `json:"passive_detection,omitempty"`
	Probe                  ProbeConfiguredFields              `json:"probe,omitempty"`
	FailureConditions      FailureConditionsConfiguredFields  `json:"failure_conditions,omitempty"`
	FailureAction          FailureActionConfiguredFields      `json:"failure_action,omitempty"`
	RecoveryConditions     RecoveryConditionsConfiguredFields `json:"recovery_conditions,omitempty"`
	RecoveryAction         RecoveryActionConfiguredFields     `json:"recovery_action,omitempty"`
}

type PassiveDetectionConfiguredFields struct {
	Enabled                        bool `json:"enabled,omitempty"`
	WindowSeconds                  bool `json:"window_seconds,omitempty"`
	MinSamples                     bool `json:"min_samples,omitempty"`
	PreferPassiveWhenSamplesEnough bool `json:"prefer_passive_when_samples_enough,omitempty"`
	ScoreDecayWhenNoSamples        bool `json:"score_decay_when_no_samples,omitempty"`
}

type ProbeConfiguredFields struct {
	Enabled                      bool `json:"enabled,omitempty"`
	Strategy                     bool `json:"strategy,omitempty"`
	IdleProbeAfterSeconds        bool `json:"idle_probe_after_seconds,omitempty"`
	IdleProbeIntervalSeconds     bool `json:"idle_probe_interval_seconds,omitempty"`
	RecoveryProbeIntervalSeconds bool `json:"recovery_probe_interval_seconds,omitempty"`
	JitterSeconds                bool `json:"jitter_seconds,omitempty"`
	Adapter                      bool `json:"adapter,omitempty"`
	APIMode                      bool `json:"api_mode,omitempty"`
	Models                       bool `json:"models,omitempty"`
	TimeoutMS                    bool `json:"timeout_ms,omitempty"`
	TTFTTimeoutMS                bool `json:"ttft_timeout_ms,omitempty"`
	MaxModelsPerRound            bool `json:"max_models_per_round,omitempty"`
}

type FailureConditionsConfiguredFields struct {
	Operator                  bool `json:"operator,omitempty"`
	ProbeConsecutiveFailures  bool `json:"probe_consecutive_failures,omitempty"`
	ProbeFailureStatusCodes   bool `json:"probe_failure_status_codes,omitempty"`
	PassiveErrorWindowSeconds bool `json:"passive_error_window_seconds,omitempty"`
	PassiveErrorStatusCodes   bool `json:"passive_error_status_codes,omitempty"`
	PassiveErrorThreshold     bool `json:"passive_error_threshold,omitempty"`
}

type FailureActionConfiguredFields struct {
	Type                              bool `json:"type,omitempty"`
	DurationSeconds                   bool `json:"duration_seconds,omitempty"`
	PriorityDelta                     bool `json:"priority_delta,omitempty"`
	MaxRepeatedEjectionsBeforeDisable bool `json:"max_repeated_ejections_before_disable,omitempty"`
}

type RecoveryConditionsConfiguredFields struct {
	SuccessThreshold    bool `json:"success_threshold,omitempty"`
	MinSuccessModels    bool `json:"min_success_models,omitempty"`
	MinModelSuccessRate bool `json:"min_model_success_rate,omitempty"`
	MaxLatencyMS        bool `json:"max_latency_ms,omitempty"`
	MaxTTFTMS           bool `json:"max_ttft_ms,omitempty"`
}

type RecoveryActionConfiguredFields struct {
	ClearError      bool `json:"clear_error,omitempty"`
	ClearRateLimit  bool `json:"clear_rate_limit,omitempty"`
	SetSchedulable  bool `json:"set_schedulable,omitempty"`
	RestorePriority bool `json:"restore_priority,omitempty"`
}

type PassiveDetectionPolicy struct {
	Enabled                        bool `json:"enabled"`
	WindowSeconds                  int  `json:"window_seconds"`
	MinSamples                     int  `json:"min_samples"`
	PreferPassiveWhenSamplesEnough bool `json:"prefer_passive_when_samples_enough"`
	ScoreDecayWhenNoSamples        bool `json:"score_decay_when_no_samples"`
}

type ProbePolicy struct {
	Enabled                      bool     `json:"enabled"`
	Strategy                     string   `json:"strategy"`
	IdleProbeAfterSeconds        int      `json:"idle_probe_after_seconds"`
	IdleProbeIntervalSeconds     int      `json:"idle_probe_interval_seconds"`
	RecoveryProbeIntervalSeconds int      `json:"recovery_probe_interval_seconds"`
	JitterSeconds                int      `json:"jitter_seconds"`
	Adapter                      string   `json:"adapter"`
	APIMode                      string   `json:"api_mode"`
	Models                       []string `json:"models"`
	TimeoutMS                    int      `json:"timeout_ms"`
	TTFTTimeoutMS                int      `json:"ttft_timeout_ms"`
	MaxModelsPerRound            int      `json:"max_models_per_round"`
}

type FailureConditionsPolicy struct {
	Operator                  string `json:"operator"`
	ProbeConsecutiveFailures  int    `json:"probe_consecutive_failures"`
	ProbeFailureStatusCodes   []int  `json:"probe_failure_status_codes"`
	PassiveErrorWindowSeconds int    `json:"passive_error_window_seconds"`
	PassiveErrorStatusCodes   []int  `json:"passive_error_status_codes"`
	PassiveErrorThreshold     int    `json:"passive_error_threshold"`
}

type FailureActionPolicy struct {
	Type                              string `json:"type"`
	DurationSeconds                   int    `json:"duration_seconds"`
	PriorityDelta                     int    `json:"priority_delta"`
	MaxRepeatedEjectionsBeforeDisable int    `json:"max_repeated_ejections_before_disable"`
}

type RecoveryConditionsPolicy struct {
	SuccessThreshold    int      `json:"success_threshold"`
	MinSuccessModels    []string `json:"min_success_models"`
	MinModelSuccessRate float64  `json:"min_model_success_rate"`
	MaxLatencyMS        int      `json:"max_latency_ms"`
	MaxTTFTMS           int      `json:"max_ttft_ms"`
}

type RecoveryActionPolicy struct {
	ClearError      bool `json:"clear_error"`
	ClearRateLimit  bool `json:"clear_rate_limit"`
	SetSchedulable  bool `json:"set_schedulable"`
	RestorePriority bool `json:"restore_priority"`
}

type SchedulerSettings struct {
	Version                         int    `json:"version,omitempty"`
	RestoreSchedulerEnabled         bool   `json:"restore_scheduler_enabled"`
	MonitorSchedulerEnabled         bool   `json:"monitor_scheduler_enabled"`
	LocalCollectionEnabled          bool   `json:"local_collection_enabled"`
	UpstreamSyncSchedulerEnabled    bool   `json:"upstream_sync_scheduler_enabled"`
	MonitorApplyMode                string `json:"monitor_apply_mode"`
	MonitorIntervalSeconds          int    `json:"monitor_interval_seconds"`
	RestoreIntervalSeconds          int    `json:"restore_interval_seconds"`
	LocalCollectionIntervalSeconds  int    `json:"local_collection_interval_seconds"`
	UpstreamScanIntervalSeconds     int    `json:"upstream_scan_interval_seconds"`
	IdleProbeAfterSeconds           int    `json:"idle_probe_after_seconds"`
	ProbeCooldownSeconds            int    `json:"probe_cooldown_seconds"`
	ProbeConcurrency                int    `json:"probe_concurrency"`
	PassiveWindowSeconds            int    `json:"passive_window_seconds"`
	HealthSignalTimeoutMilliseconds int    `json:"health_signal_timeout_ms"`
}

type fileState struct {
	NextID            int64                                       `json:"next_id"`
	Sites             []domain.Site                               `json:"sites"`
	LocalSite         *domain.LocalSite                           `json:"local_site,omitempty"`
	UpstreamSites     []domain.UpstreamSite                       `json:"upstream_sites,omitempty"`
	Inventories       map[string]InventoryRecord                  `json:"inventories"`
	ProbeResults      map[string]ProbeRecord                      `json:"probe_results"`
	ProbeRuns         map[string]ProbeRunRecord                   `json:"probe_runs,omitempty"`
	DecisionPlans     map[string]DecisionPlanRecord               `json:"decision_plans"`
	Events            []EventRecord                               `json:"events"`
	ActuatorRuns      map[string]ActuatorRunRecord                `json:"actuator_runs"`
	ActuatorKeys      map[string]string                           `json:"actuator_keys"`
	RestoreSchedules  map[string]RestoreScheduleRecord            `json:"restore_schedules"`
	UpstreamKeys      map[string]UpstreamKeyRecord                `json:"upstream_keys"`
	UpstreamKeyLinks  map[string]UpstreamKeyAccountLinkRecord     `json:"upstream_key_links"`
	CostSnapshots     []CostSnapshotRecord                        `json:"cost_snapshots"`
	BalanceSamples    []BalanceSampleRecord                       `json:"balance_samples"`
	Policies          map[string]MonitoringPolicyRecord           `json:"policies"`
	AlertChannels     map[string]AlertChannelRecord               `json:"alert_channels"`
	AlertDeliveries   []AlertDeliveryRecord                       `json:"alert_deliveries"`
	AccountControls   map[string]AccountControlStateRecord        `json:"account_controls,omitempty"`
	UpstreamGroups    map[string][]domain.UpstreamGroup           `json:"upstream_groups,omitempty"`
	UpstreamAPIKeys   map[string][]domain.UpstreamAPIKey          `json:"upstream_api_keys,omitempty"`
	UpstreamBalances  map[string][]domain.UpstreamBalanceSnapshot `json:"upstream_balances,omitempty"`
	SchedulerSettings SchedulerSettings                           `json:"scheduler_settings,omitempty"`
	OverviewSnapshots map[string]OverviewSnapshotRecord           `json:"overview_snapshots,omitempty"`
	AccountSnapshots  map[string]AccountHealthSnapshotRecord      `json:"account_snapshots,omitempty"`
	GroupSnapshots    map[string]GroupHealthSnapshotRecord        `json:"group_snapshots,omitempty"`
}

func NewFileStore(path string) (*FileStore, error) {
	if path == "" {
		return nil, fmt.Errorf("store path is required")
	}
	store := &FileStore{path: path}
	state, err := store.load()
	if err != nil {
		return nil, err
	}
	if state.NextID == 0 {
		state.NextID = 1
		if err := store.save(state); err != nil {
			return nil, err
		}
	}
	return store, nil
}

func DefaultSchedulerSettings() SchedulerSettings {
	return SchedulerSettings{
		RestoreSchedulerEnabled:         true,
		MonitorSchedulerEnabled:         true,
		LocalCollectionEnabled:          true,
		UpstreamSyncSchedulerEnabled:    true,
		MonitorApplyMode:                "dry_run",
		MonitorIntervalSeconds:          300,
		RestoreIntervalSeconds:          60,
		LocalCollectionIntervalSeconds:  60,
		UpstreamScanIntervalSeconds:     60,
		IdleProbeAfterSeconds:           1800,
		ProbeCooldownSeconds:            600,
		ProbeConcurrency:                4,
		PassiveWindowSeconds:            300,
		HealthSignalTimeoutMilliseconds: 1500,
		Version:                         1,
	}
}

func normalizeSchedulerSettings(settings SchedulerSettings) SchedulerSettings {
	defaults := DefaultSchedulerSettings()
	if settings.Version <= 0 {
		settings.RestoreSchedulerEnabled = defaults.RestoreSchedulerEnabled
		settings.MonitorSchedulerEnabled = defaults.MonitorSchedulerEnabled
		settings.LocalCollectionEnabled = defaults.LocalCollectionEnabled
		settings.UpstreamSyncSchedulerEnabled = defaults.UpstreamSyncSchedulerEnabled
		settings.Version = defaults.Version
	}
	if settings.MonitorApplyMode == "" {
		settings.MonitorApplyMode = defaults.MonitorApplyMode
	}
	switch settings.MonitorApplyMode {
	case "dry_run", "canary", "auto":
	default:
		settings.MonitorApplyMode = defaults.MonitorApplyMode
	}
	if settings.MonitorIntervalSeconds <= 0 {
		settings.MonitorIntervalSeconds = defaults.MonitorIntervalSeconds
	}
	if settings.RestoreIntervalSeconds <= 0 {
		settings.RestoreIntervalSeconds = defaults.RestoreIntervalSeconds
	}
	if settings.LocalCollectionIntervalSeconds <= 0 {
		settings.LocalCollectionIntervalSeconds = defaults.LocalCollectionIntervalSeconds
	}
	if settings.UpstreamScanIntervalSeconds <= 0 {
		settings.UpstreamScanIntervalSeconds = defaults.UpstreamScanIntervalSeconds
	}
	if settings.IdleProbeAfterSeconds <= 0 {
		settings.IdleProbeAfterSeconds = defaults.IdleProbeAfterSeconds
	}
	if settings.ProbeCooldownSeconds <= 0 {
		settings.ProbeCooldownSeconds = defaults.ProbeCooldownSeconds
	}
	if settings.ProbeConcurrency <= 0 {
		settings.ProbeConcurrency = defaults.ProbeConcurrency
	}
	if settings.PassiveWindowSeconds <= 0 {
		settings.PassiveWindowSeconds = defaults.PassiveWindowSeconds
	}
	if settings.HealthSignalTimeoutMilliseconds <= 0 {
		settings.HealthSignalTimeoutMilliseconds = defaults.HealthSignalTimeoutMilliseconds
	}
	return settings
}

func (s *FileStore) SaveSchedulerSettings(_ context.Context, settings SchedulerSettings) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return err
	}
	state.SchedulerSettings = normalizeSchedulerSettings(settings)
	return s.save(state)
}

func (s *FileStore) GetSchedulerSettings(_ context.Context) (SchedulerSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return SchedulerSettings{}, err
	}
	return normalizeSchedulerSettings(state.SchedulerSettings), nil
}

func (s *FileStore) CreateSite(_ context.Context, site domain.Site) (domain.Site, error) {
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

func (s *FileStore) ListSites(_ context.Context) ([]domain.Site, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return nil, err
	}
	return append([]domain.Site(nil), state.Sites...), nil
}

func (s *FileStore) GetSite(_ context.Context, siteID string) (domain.Site, bool, error) {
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

func (s *FileStore) DeleteSite(_ context.Context, siteID string) (bool, error) {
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

func (s *FileStore) SaveLocalSite(_ context.Context, site domain.LocalSite) (domain.LocalSite, error) {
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
	site.AdminTokenConfigured = strings.TrimSpace(site.AdminToken) != ""
	state.LocalSite = &site
	return site, s.save(state)
}

func (s *FileStore) GetLocalSite(_ context.Context) (domain.LocalSite, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return domain.LocalSite{}, false, err
	}
	if state.LocalSite != nil {
		return *state.LocalSite, true, nil
	}
	site, ok := localSiteFromLegacySites(state.Sites)
	return site, ok, nil
}

func (s *FileStore) DeleteLocalSite(_ context.Context) (bool, error) {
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
	delete(state.Inventories, "local")
	delete(state.OverviewSnapshots, "local")
	delete(state.AccountSnapshots, "local")
	delete(state.GroupSnapshots, "local")
	for key, record := range state.ProbeResults {
		if record.SiteID == "local" {
			delete(state.ProbeResults, key)
		}
	}
	for key, record := range state.DecisionPlans {
		if record.SiteID == "local" {
			delete(state.DecisionPlans, key)
		}
	}
	state.Events = filterBySite(state.Events, "local", func(record EventRecord) string { return record.SiteID })
	return true, s.save(state)
}

func (s *FileStore) CreateUpstreamSite(_ context.Context, site domain.UpstreamSite) (domain.UpstreamSite, error) {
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
	site.PasswordConfigured = strings.TrimSpace(site.Password) != ""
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

func (s *FileStore) UpdateUpstreamSite(_ context.Context, site domain.UpstreamSite) (domain.UpstreamSite, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return domain.UpstreamSite{}, err
	}
	for index := range state.UpstreamSites {
		if state.UpstreamSites[index].ID != site.ID {
			continue
		}
		existing := state.UpstreamSites[index]
		if strings.TrimSpace(site.Password) == "" {
			site.Password = existing.Password
		}
		if strings.TrimSpace(site.AccessToken) == "" {
			site.AccessToken = existing.AccessToken
		}
		if strings.TrimSpace(site.RefreshToken) == "" {
			site.RefreshToken = existing.RefreshToken
		}
		if site.TokenExpiresAt == nil {
			site.TokenExpiresAt = existing.TokenExpiresAt
		}
		if site.CreatedAt.IsZero() {
			site.CreatedAt = existing.CreatedAt
		}
		site.UpdatedAt = time.Now()
		site.PasswordConfigured = strings.TrimSpace(site.Password) != "" || existing.PasswordConfigured
		state.UpstreamSites[index] = site
		if err := s.save(state); err != nil {
			return domain.UpstreamSite{}, err
		}
		return site, nil
	}
	return domain.UpstreamSite{}, fmt.Errorf("upstream site not found")
}

func (s *FileStore) GetUpstreamSite(_ context.Context, siteID string) (domain.UpstreamSite, bool, error) {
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

func (s *FileStore) ListUpstreamSites(_ context.Context) ([]domain.UpstreamSite, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return nil, err
	}
	return append([]domain.UpstreamSite(nil), state.UpstreamSites...), nil
}

func (s *FileStore) DeleteUpstreamSite(_ context.Context, siteID string) (bool, error) {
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

func (s *FileStore) SaveUpstreamGroups(_ context.Context, siteID string, groups []domain.UpstreamGroup) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return err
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

func (s *FileStore) ListUpstreamGroups(_ context.Context, siteID string) ([]domain.UpstreamGroup, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return nil, err
	}
	return append([]domain.UpstreamGroup(nil), state.UpstreamGroups[siteID]...), nil
}

func (s *FileStore) SaveUpstreamAPIKeys(_ context.Context, siteID string, keys []domain.UpstreamAPIKey) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return err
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

func (s *FileStore) ListUpstreamAPIKeys(_ context.Context, siteID string) ([]domain.UpstreamAPIKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return nil, err
	}
	return append([]domain.UpstreamAPIKey(nil), state.UpstreamAPIKeys[siteID]...), nil
}

func (s *FileStore) SaveUpstreamBalanceSnapshot(_ context.Context, snapshot domain.UpstreamBalanceSnapshot) (domain.UpstreamBalanceSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return domain.UpstreamBalanceSnapshot{}, err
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

func (s *FileStore) GetLatestUpstreamBalance(_ context.Context, siteID string) (domain.UpstreamBalanceSnapshot, bool, error) {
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

func (s *FileStore) SaveInventory(_ context.Context, siteID string, inventory domain.Inventory) error {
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
	if state.LocalSite != nil && state.LocalSite.ID == siteID {
		state.LocalSite.LastSyncAt = &now
		state.LocalSite.LastSyncStatus = "success"
		state.LocalSite.LastSyncError = ""
		state.LocalSite.UpdatedAt = now
	}
	return s.save(state)
}

func (s *FileStore) GetLatestInventory(_ context.Context, siteID string) (InventoryRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return InventoryRecord{}, false, err
	}
	record, ok := state.Inventories[siteID]
	return record, ok, nil
}

func (s *FileStore) SaveOverviewSnapshot(_ context.Context, record OverviewSnapshotRecord) error {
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

func (s *FileStore) GetLatestOverviewSnapshot(_ context.Context, siteID string) (OverviewSnapshotRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return OverviewSnapshotRecord{}, false, err
	}
	record, ok := state.OverviewSnapshots[siteID]
	return record, ok, nil
}

func (s *FileStore) SaveAccountHealthSnapshot(_ context.Context, record AccountHealthSnapshotRecord) error {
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

func (s *FileStore) GetLatestAccountHealthSnapshot(_ context.Context, siteID string) (AccountHealthSnapshotRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return AccountHealthSnapshotRecord{}, false, err
	}
	record, ok := state.AccountSnapshots[siteID]
	return record, ok, nil
}

func (s *FileStore) SaveGroupHealthSnapshot(_ context.Context, record GroupHealthSnapshotRecord) error {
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

func (s *FileStore) GetLatestGroupHealthSnapshot(_ context.Context, siteID string) (GroupHealthSnapshotRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return GroupHealthSnapshotRecord{}, false, err
	}
	record, ok := state.GroupSnapshots[siteID]
	return record, ok, nil
}

func (s *FileStore) SaveProbeResult(_ context.Context, record ProbeRecord) error {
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

func (s *FileStore) GetLatestProbeResult(_ context.Context, siteID string, accountID int64) (ProbeRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return ProbeRecord{}, false, err
	}
	record, ok := state.ProbeResults[probeKey(siteID, accountID)]
	return record, ok, nil
}

func (s *FileStore) SaveProbeRun(_ context.Context, run ProbeRunRecord) (ProbeRunRecord, error) {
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

func (s *FileStore) GetLatestProbeRun(_ context.Context, siteID string, accountID int64) (ProbeRunRecord, bool, error) {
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

func (s *FileStore) ListProbeRuns(_ context.Context, siteID string, accountID int64, limit int) ([]ProbeRunRecord, error) {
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

func (s *FileStore) SaveAccountControlState(_ context.Context, record AccountControlStateRecord) (AccountControlStateRecord, error) {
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

func (s *FileStore) GetAccountControlState(_ context.Context, siteID string, accountID int64) (AccountControlStateRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return AccountControlStateRecord{}, false, err
	}
	record, ok := state.AccountControls[accountControlKey(siteID, accountID)]
	return record, ok, nil
}

func (s *FileStore) ListAccountControlStates(_ context.Context, siteID string) ([]AccountControlStateRecord, error) {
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

func (s *FileStore) SaveDecisionPlan(_ context.Context, plan DecisionPlanRecord) (DecisionPlanRecord, error) {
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

func (s *FileStore) GetDecisionPlan(_ context.Context, planID string) (DecisionPlanRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return DecisionPlanRecord{}, false, err
	}
	plan, ok := state.DecisionPlans[planID]
	return plan, ok, nil
}

func (s *FileStore) SaveEvent(_ context.Context, event EventRecord) (SaveEventResult, error) {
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

func (s *FileStore) ListEvents(_ context.Context, siteID string, limit int) ([]EventRecord, error) {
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

func (s *FileStore) GetEvent(_ context.Context, eventID string) (EventRecord, bool, error) {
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

func (s *FileStore) SaveAlertChannel(_ context.Context, channel AlertChannelRecord) (AlertChannelRecord, error) {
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

func (s *FileStore) ListAlertChannels(_ context.Context, siteID string) ([]AlertChannelRecord, error) {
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

func (s *FileStore) SaveAlertDelivery(_ context.Context, delivery AlertDeliveryRecord) (AlertDeliveryRecord, error) {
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

func (s *FileStore) ListAlertDeliveries(_ context.Context, siteID string, limit int) ([]AlertDeliveryRecord, error) {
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

func (s *FileStore) SaveActuatorRun(_ context.Context, run ActuatorRunRecord) (ActuatorRunRecord, error) {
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

func (s *FileStore) GetActuatorRunByKey(_ context.Context, siteID string, key string) (ActuatorRunRecord, bool, error) {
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

func (s *FileStore) GetActuatorRun(_ context.Context, runID string) (ActuatorRunRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return ActuatorRunRecord{}, false, err
	}
	run, ok := state.ActuatorRuns[runID]
	return run, ok, nil
}

func (s *FileStore) ListActuatorRuns(_ context.Context, siteID string, limit int) ([]ActuatorRunRecord, error) {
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

func (s *FileStore) SaveRestoreSchedule(_ context.Context, schedule RestoreScheduleRecord) (RestoreScheduleRecord, error) {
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

func (s *FileStore) ListDueRestoreSchedules(_ context.Context, siteID string, now time.Time, limit int) ([]RestoreScheduleRecord, error) {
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

func (s *FileStore) MarkRestoreScheduleStatus(_ context.Context, scheduleID string, status string, message string) error {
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

func (s *FileStore) SaveUpstreamKey(_ context.Context, key UpstreamKeyRecord) (UpstreamKeyRecord, error) {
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

func (s *FileStore) ListUpstreamKeys(_ context.Context, siteID string) ([]UpstreamKeyRecord, error) {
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

func (s *FileStore) GetUpstreamKey(_ context.Context, keyID string) (UpstreamKeyRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.load()
	if err != nil {
		return UpstreamKeyRecord{}, false, err
	}
	key, ok := state.UpstreamKeys[keyID]
	return key, ok, nil
}

func (s *FileStore) SaveUpstreamKeyAccountLink(_ context.Context, link UpstreamKeyAccountLinkRecord) (UpstreamKeyAccountLinkRecord, error) {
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

func (s *FileStore) ListUpstreamKeyAccountLinks(_ context.Context, siteID string, upstreamKeyID string) ([]UpstreamKeyAccountLinkRecord, error) {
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

func (s *FileStore) SaveCostSnapshot(_ context.Context, snapshot CostSnapshotRecord) (CostSnapshotRecord, error) {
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

func (s *FileStore) ListCostSnapshots(_ context.Context, upstreamKeyID string) ([]CostSnapshotRecord, error) {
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

func (s *FileStore) SaveBalanceSample(_ context.Context, sample BalanceSampleRecord) (BalanceSampleRecord, error) {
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

func (s *FileStore) GetLatestBalanceSample(_ context.Context, siteID string) (BalanceSampleRecord, bool, error) {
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

func (s *FileStore) SaveMonitoringPolicy(_ context.Context, policy MonitoringPolicyRecord) (MonitoringPolicyRecord, error) {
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

func (s *FileStore) ListMonitoringPolicies(_ context.Context, siteID string) ([]MonitoringPolicyRecord, error) {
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

func (s *FileStore) load() (fileState, error) {
	content, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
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
			}, nil
		}
		return fileState{}, err
	}
	var state fileState
	if err := json.Unmarshal(content, &state); err != nil {
		return fileState{}, err
	}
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
	return state, nil
}

func accountControlKey(siteID string, accountID int64) string {
	return fmt.Sprintf("%s:%d", siteID, accountID)
}

func applyProbeRunDefaults(run *ProbeRunRecord) {
	now := time.Now()
	if run.StartedAt.IsZero() {
		run.StartedAt = now
	}
	if run.FinishedAt.IsZero() {
		run.FinishedAt = run.StartedAt
	}
	if run.CreatedAt.IsZero() {
		run.CreatedAt = now
	}
	for index := range run.Results {
		if run.Results[index].ProbeRunID == "" {
			run.Results[index].ProbeRunID = run.ID
		}
		if run.Results[index].ID == "" {
			run.Results[index].ID = fmt.Sprintf("%s_result_%d", run.ID, index+1)
		}
		if run.Results[index].CreatedAt.IsZero() {
			run.Results[index].CreatedAt = run.FinishedAt
		}
	}
}

func probeRunsForAccount(all map[string]ProbeRunRecord, siteID string, accountID int64) []ProbeRunRecord {
	runs := make([]ProbeRunRecord, 0, len(all))
	for _, run := range all {
		if run.SiteID == siteID && run.AccountID == accountID {
			runs = append(runs, run)
		}
	}
	sort.SliceStable(runs, func(i, j int) bool {
		left := probeRunSortTime(runs[i])
		right := probeRunSortTime(runs[j])
		if !left.Equal(right) {
			return left.After(right)
		}
		return runs[i].ID > runs[j].ID
	})
	return runs
}

func probeRunSortTime(run ProbeRunRecord) time.Time {
	if !run.FinishedAt.IsZero() {
		return run.FinishedAt
	}
	if !run.StartedAt.IsZero() {
		return run.StartedAt
	}
	return run.CreatedAt
}

func applyAccountControlStateDefaults(record *AccountControlStateRecord) {
	now := time.Now()
	if record.CreatedAt.IsZero() {
		record.CreatedAt = now
	}
	record.UpdatedAt = now
	if record.ControlState == "" {
		switch {
		case !record.MonitorEnabled:
			record.ControlState = "unmanaged"
		case record.Managed:
			record.ControlState = "managed_healthy"
		default:
			record.ControlState = "observing"
		}
	}
}

func applyMonitoringPolicyDefaults(policy *MonitoringPolicyRecord) {
	if policy.Mode == "" {
		policy.Mode = "stability_first"
	}
	if policy.PassiveDetection.WindowSeconds == 0 {
		policy.PassiveDetection = PassiveDetectionPolicy{
			Enabled:                        true,
			WindowSeconds:                  300,
			MinSamples:                     10,
			PreferPassiveWhenSamplesEnough: true,
			ScoreDecayWhenNoSamples:        true,
		}
	}
	if policy.Probe.Strategy == "" {
		if !policy.ConfiguredFields.Probe.Enabled {
			policy.Probe.Enabled = true
		}
		policy.Probe.Strategy = "passive_first"
	}
	if policy.Probe.IdleProbeAfterSeconds == 0 {
		policy.Probe.IdleProbeAfterSeconds = 3600
	}
	if policy.Probe.IdleProbeIntervalSeconds == 0 {
		policy.Probe.IdleProbeIntervalSeconds = 3600
	}
	if policy.Probe.RecoveryProbeIntervalSeconds == 0 {
		policy.Probe.RecoveryProbeIntervalSeconds = 120
	}
	if policy.Probe.JitterSeconds == 0 {
		policy.Probe.JitterSeconds = 20
	}
	if policy.Probe.Adapter == "" {
		policy.Probe.Adapter = "openai"
	}
	if policy.Probe.APIMode == "" {
		policy.Probe.APIMode = "responses"
	}
	if !policy.ExplicitEmptyFields.ProbeModels && policy.Probe.Models == nil {
		policy.Probe.Models = []string{"gpt-4.1-mini"}
	}
	if policy.Probe.TimeoutMS == 0 {
		policy.Probe.TimeoutMS = 10000
	}
	if policy.Probe.TTFTTimeoutMS == 0 {
		policy.Probe.TTFTTimeoutMS = 10000
	}
	if policy.Probe.MaxModelsPerRound == 0 {
		policy.Probe.MaxModelsPerRound = 3
	}
	if policy.FailureConditions.Operator == "" {
		policy.FailureConditions.Operator = "or"
	}
	if policy.FailureConditions.ProbeConsecutiveFailures == 0 {
		policy.FailureConditions.ProbeConsecutiveFailures = 3
	}
	if policy.FailureConditions.ProbeFailureStatusCodes == nil {
		policy.FailureConditions.ProbeFailureStatusCodes = []int{401, 402, 403, 429, 500, 502, 503, 504, 529}
	}
	if policy.FailureConditions.PassiveErrorWindowSeconds == 0 {
		policy.FailureConditions.PassiveErrorWindowSeconds = 60
	}
	if policy.FailureConditions.PassiveErrorStatusCodes == nil {
		policy.FailureConditions.PassiveErrorStatusCodes = []int{500, 502, 503, 504}
	}
	if policy.FailureConditions.PassiveErrorThreshold == 0 {
		policy.FailureConditions.PassiveErrorThreshold = 5
	}
	if policy.FailureAction.Type == "" {
		policy.FailureAction.Type = "temp_unschedulable"
	}
	if policy.FailureAction.DurationSeconds == 0 {
		policy.FailureAction.DurationSeconds = 300
	}
	if policy.FailureAction.PriorityDelta == 0 {
		policy.FailureAction.PriorityDelta = 30
	}
	if policy.FailureAction.MaxRepeatedEjectionsBeforeDisable == 0 {
		policy.FailureAction.MaxRepeatedEjectionsBeforeDisable = 5
	}
	if policy.RecoveryConditions.SuccessThreshold == 0 {
		policy.RecoveryConditions.SuccessThreshold = 3
	}
	if policy.RecoveryConditions.MinSuccessModels == nil {
		policy.RecoveryConditions.MinSuccessModels = []string{}
	}
	if policy.RecoveryConditions.MinModelSuccessRate == 0 {
		policy.RecoveryConditions.MinModelSuccessRate = 1
	}
	if policy.RecoveryConditions.MaxLatencyMS == 0 {
		policy.RecoveryConditions.MaxLatencyMS = 10000
	}
	if policy.RecoveryConditions.MaxTTFTMS == 0 {
		policy.RecoveryConditions.MaxTTFTMS = 10000
	}
	if !policy.RecoveryAction.ClearError && !policy.RecoveryAction.ClearRateLimit && !policy.RecoveryAction.SetSchedulable && !policy.RecoveryAction.RestorePriority {
		policy.RecoveryAction = RecoveryActionPolicy{
			ClearError:      true,
			ClearRateLimit:  true,
			SetSchedulable:  true,
			RestorePriority: true,
		}
	}
}

func suppressDuplicateEvent(state *fileState, event EventRecord) (EventRecord, bool) {
	if shouldAlwaysBroadcastEvent(event.EventType) {
		return EventRecord{}, false
	}
	const suppressionWindow = 10 * time.Minute
	for i := len(state.Events) - 1; i >= 0; i-- {
		existing := state.Events[i]
		if existing.SiteID != event.SiteID || existing.AccountID != event.AccountID || existing.EventType != event.EventType {
			continue
		}
		lastSeen := existing.LastSeenAt
		if lastSeen.IsZero() {
			lastSeen = existing.CreatedAt
		}
		if event.CreatedAt.Sub(lastSeen) > suppressionWindow {
			return EventRecord{}, false
		}
		existing.SuppressedCount++
		existing.LastSeenAt = event.CreatedAt
		existing.Message = event.Message
		if event.Payload != nil {
			existing.Payload = event.Payload
		}
		state.Events[i] = existing
		return existing, true
	}
	return EventRecord{}, false
}

func shouldAlwaysBroadcastEvent(eventType string) bool {
	switch eventType {
	case "account_recovered":
		return true
	default:
		return false
	}
}

func (s *FileStore) save(state fileState) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	state.SchedulerSettings = normalizeSchedulerSettings(state.SchedulerSettings)
	tmp := s.path + ".tmp"
	content, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(tmp, content, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func probeKey(siteID string, accountID int64) string {
	return fmt.Sprintf("%s:%d", siteID, accountID)
}

func actuatorKey(siteID string, key string) string {
	return siteID + ":" + key
}

func filterBySite[T any](items []T, siteID string, getSiteID func(T) string) []T {
	if len(items) == 0 {
		return items
	}
	next := items[:0]
	for _, item := range items {
		if getSiteID(item) != siteID {
			next = append(next, item)
		}
	}
	return next
}
