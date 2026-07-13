package domain

import (
	"fmt"
	"strings"
	"time"
)

const (
	SiteRoleLocal    = "local"
	SiteRoleUpstream = "upstream"
	SiteRoleBoth     = "both"

	SiteStatusActive   = "active"
	SiteStatusInactive = "inactive"
	SiteStatusError    = "error"
)

type Site struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	BaseURL    string     `json:"base_url"`
	AdminToken string     `json:"admin_token,omitempty"`
	Role       string     `json:"role"`
	Status     string     `json:"status"`
	LastSyncAt *time.Time `json:"last_sync_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

type LocalSite struct {
	ID                   string     `json:"id"`
	Name                 string     `json:"name"`
	BaseURL              string     `json:"base_url"`
	AdminToken           string     `json:"admin_token,omitempty"`
	AdminTokenConfigured bool       `json:"admin_token_configured"`
	Status               string     `json:"status"`
	LastConnectionTestAt *time.Time `json:"last_connection_test_at,omitempty"`
	LastSyncAt           *time.Time `json:"last_sync_at,omitempty"`
	LastSyncStatus       string     `json:"last_sync_status,omitempty"`
	LastSyncError        string     `json:"last_sync_error,omitempty"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

type UpstreamSite struct {
	ID                      string     `json:"id"`
	Name                    string     `json:"name"`
	BaseURL                 string     `json:"base_url"`
	Username                string     `json:"username"`
	Password                string     `json:"password,omitempty"`
	PasswordConfigured      bool       `json:"password_configured"`
	AccessToken             string     `json:"access_token,omitempty"`
	RefreshToken            string     `json:"refresh_token,omitempty"`
	TokenExpiresAt          *time.Time `json:"token_expires_at,omitempty"`
	RechargeRatioCNYPerUSD  float64    `json:"recharge_ratio_cny_per_usd"`
	RechargeRatioSource     string     `json:"recharge_ratio_source"`
	SyncEnabled             bool       `json:"sync_enabled"`
	SyncIntervalSeconds     int        `json:"sync_interval_seconds"`
	BalanceLowThreshold     float64    `json:"balance_low_threshold,omitempty"`
	ETALowThresholdHours    float64    `json:"eta_low_threshold_hours,omitempty"`
	NotifyGroupChanges      bool       `json:"notify_group_changes"`
	NotifyKeyChanges        bool       `json:"notify_key_changes"`
	Status                  string     `json:"status"`
	LastLoginAt             *time.Time `json:"last_login_at,omitempty"`
	LastSyncAt              *time.Time `json:"last_sync_at,omitempty"`
	NextSyncAt              *time.Time `json:"next_sync_at,omitempty"`
	LastSyncStatus          string     `json:"last_sync_status,omitempty"`
	LastSyncError           string     `json:"last_sync_error,omitempty"`
	ConsecutiveSyncFailures int        `json:"consecutive_sync_failures,omitempty"`
	CreatedAt               time.Time  `json:"created_at"`
	UpdatedAt               time.Time  `json:"updated_at"`
}

type UpstreamGroup struct {
	ID                     string    `json:"id"`
	UpstreamSiteID         string    `json:"upstream_site_id"`
	RemoteGroupID          string    `json:"remote_group_id"`
	Name                   string    `json:"name"`
	Platform               string    `json:"platform"`
	RateMultiplier         float64   `json:"rate_multiplier"`
	RechargeRatioCNYPerUSD float64   `json:"recharge_ratio_cny_per_usd"`
	UnitCostCNYPerUSD      float64   `json:"unit_cost_cny_per_usd"`
	Status                 string    `json:"status"`
	FirstSeenAt            time.Time `json:"first_seen_at"`
	LastSeenAt             time.Time `json:"last_seen_at"`
	UpdatedAt              time.Time `json:"updated_at"`
}

type UpstreamAPIKey struct {
	ID                    string    `json:"id"`
	UpstreamSiteID        string    `json:"upstream_site_id"`
	RemoteKeyID           string    `json:"remote_key_id"`
	Name                  string    `json:"name"`
	KeyPrefix             string    `json:"key_prefix,omitempty"`
	KeySuffix             string    `json:"key_suffix,omitempty"`
	KeyPlaintextEncrypted string    `json:"key_plaintext_encrypted,omitempty"`
	RemoteGroupID         string    `json:"remote_group_id,omitempty"`
	GroupName             string    `json:"group_name,omitempty"`
	Platform              string    `json:"platform,omitempty"`
	Status                string    `json:"status"`
	FirstSeenAt           time.Time `json:"first_seen_at"`
	LastSeenAt            time.Time `json:"last_seen_at"`
	CreatedAt             time.Time `json:"created_at,omitempty"`
	UpdatedAt             time.Time `json:"updated_at"`
}

type UpstreamBalanceSnapshot struct {
	ID              string    `json:"id"`
	UpstreamSiteID  string    `json:"upstream_site_id"`
	AvailableCredit float64   `json:"available_credit"`
	Currency        string    `json:"currency,omitempty"`
	Source          string    `json:"source"`
	BurnRate1H      float64   `json:"burn_rate_1h,omitempty"`
	BurnRate6H      float64   `json:"burn_rate_6h,omitempty"`
	BurnRate24H     float64   `json:"burn_rate_24h,omitempty"`
	ETAHours        float64   `json:"eta_hours,omitempty"`
	CapturedAt      time.Time `json:"captured_at"`
}

type CreateSiteInput struct {
	Name       string
	BaseURL    string
	AdminToken string
	Role       string
}

type LocalSiteInput struct {
	Name       string
	BaseURL    string
	AdminToken string
}

type UpstreamSiteInput struct {
	Name                 string
	BaseURL              string
	Username             string
	Password             string
	ManualRatio          float64
	SyncEnabled          *bool
	SyncIntervalSeconds  int
	BalanceLowThreshold  float64
	ETALowThresholdHours float64
	NotifyGroupChanges   *bool
	NotifyKeyChanges     *bool
}

func NewSite(input CreateSiteInput) (Site, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(input.BaseURL), "/")
	if baseURL == "" {
		return Site{}, fmt.Errorf("base URL is required")
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = baseURL
	}
	role := strings.TrimSpace(input.Role)
	if role == "" {
		role = SiteRoleLocal
	}
	now := time.Now()
	return Site{
		Name:       name,
		BaseURL:    baseURL,
		AdminToken: input.AdminToken,
		Role:       role,
		Status:     SiteStatusActive,
		CreatedAt:  now,
		UpdatedAt:  now,
	}, nil
}

func NewLocalSite(input LocalSiteInput) (LocalSite, error) {
	baseURL := normalizeBaseURL(input.BaseURL)
	if baseURL == "" {
		return LocalSite{}, fmt.Errorf("base URL is required")
	}
	adminToken := strings.TrimSpace(input.AdminToken)
	if adminToken == "" {
		return LocalSite{}, fmt.Errorf("admin token is required")
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = baseURL
	}
	now := time.Now()
	return LocalSite{
		ID:                   "local",
		Name:                 name,
		BaseURL:              baseURL,
		AdminToken:           adminToken,
		AdminTokenConfigured: true,
		Status:               SiteStatusActive,
		CreatedAt:            now,
		UpdatedAt:            now,
	}, nil
}

func NewUpstreamSite(input UpstreamSiteInput) (UpstreamSite, error) {
	baseURL := normalizeBaseURL(input.BaseURL)
	if baseURL == "" {
		return UpstreamSite{}, fmt.Errorf("base URL is required")
	}
	username := strings.TrimSpace(input.Username)
	if username == "" {
		return UpstreamSite{}, fmt.Errorf("username is required")
	}
	password := strings.TrimSpace(input.Password)
	if password == "" {
		return UpstreamSite{}, fmt.Errorf("password is required")
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = baseURL
	}
	syncEnabled := true
	if input.SyncEnabled != nil {
		syncEnabled = *input.SyncEnabled
	}
	notifyGroupChanges := true
	if input.NotifyGroupChanges != nil {
		notifyGroupChanges = *input.NotifyGroupChanges
	}
	notifyKeyChanges := true
	if input.NotifyKeyChanges != nil {
		notifyKeyChanges = *input.NotifyKeyChanges
	}
	interval := input.SyncIntervalSeconds
	if interval == 0 {
		interval = 600
	}
	if interval < 60 {
		interval = 60
	}
	ratioSource := "unknown"
	if input.ManualRatio > 0 {
		ratioSource = "manual"
	}
	now := time.Now()
	return UpstreamSite{
		Name:                   name,
		BaseURL:                baseURL,
		Username:               username,
		Password:               password,
		PasswordConfigured:     true,
		RechargeRatioCNYPerUSD: input.ManualRatio,
		RechargeRatioSource:    ratioSource,
		SyncEnabled:            syncEnabled,
		SyncIntervalSeconds:    interval,
		BalanceLowThreshold:    input.BalanceLowThreshold,
		ETALowThresholdHours:   input.ETALowThresholdHours,
		NotifyGroupChanges:     notifyGroupChanges,
		NotifyKeyChanges:       notifyKeyChanges,
		Status:                 SiteStatusActive,
		CreatedAt:              now,
		UpdatedAt:              now,
	}, nil
}

func normalizeBaseURL(value string) string {
	return strings.TrimRight(strings.TrimSpace(value), "/")
}
