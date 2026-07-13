package upstream

import (
	"context"
	"fmt"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

type Store interface {
	GetUpstreamSite(ctx context.Context, siteID string) (domain.UpstreamSite, bool, error)
	UpdateUpstreamSite(ctx context.Context, site domain.UpstreamSite) (domain.UpstreamSite, error)
	SaveUpstreamGroups(ctx context.Context, siteID string, groups []domain.UpstreamGroup) error
	ListUpstreamGroups(ctx context.Context, siteID string) ([]domain.UpstreamGroup, error)
	SaveUpstreamAPIKeys(ctx context.Context, siteID string, keys []domain.UpstreamAPIKey) error
	ListUpstreamAPIKeys(ctx context.Context, siteID string) ([]domain.UpstreamAPIKey, error)
	SaveUpstreamBalanceSnapshot(ctx context.Context, snapshot domain.UpstreamBalanceSnapshot) (domain.UpstreamBalanceSnapshot, error)
	SaveEvent(ctx context.Context, event storage.EventRecord) (storage.SaveEventResult, error)
}

type SyncConfig struct {
	Store      Store
	UserClient *UserClient
}

type SyncService struct {
	store      Store
	userClient *UserClient
}

type SyncResult struct {
	UpstreamSiteID  string  `json:"upstream_site_id"`
	AvailableCredit float64 `json:"available_credit"`
	GroupCount      int     `json:"group_count"`
	APIKeyCount     int     `json:"api_key_count"`
	SyncedAt        string  `json:"synced_at"`
}

func NewSyncService(cfg SyncConfig) *SyncService {
	client := cfg.UserClient
	if client == nil {
		client = NewUserClient(UserClientConfig{})
	}
	return &SyncService{store: cfg.Store, userClient: client}
}

func (s *SyncService) SyncSite(ctx context.Context, siteID string) (SyncResult, error) {
	if s.store == nil {
		return SyncResult{}, fmt.Errorf("store is required")
	}
	site, ok, err := s.store.GetUpstreamSite(ctx, siteID)
	if err != nil {
		return SyncResult{}, err
	}
	if !ok {
		return SyncResult{}, fmt.Errorf("upstream site not found")
	}

	now := time.Now()
	updated, err := s.userClient.EnsureToken(ctx, site)
	if err != nil {
		site.LastSyncStatus = "failed"
		site.LastSyncError = err.Error()
		site.ConsecutiveSyncFailures++
		site.Status = "auth_failed"
		_, _ = s.store.UpdateUpstreamSite(ctx, site)
		_, _ = s.store.SaveEvent(ctx, storage.EventRecord{
			SiteID:    site.ID,
			Level:     "error",
			EventType: "upstream_auth_failed",
			Title:     "上游登录失败",
			Message:   err.Error(),
			CreatedAt: now,
		})
		return SyncResult{}, err
	}
	site = updated

	billing, updated, err := s.userClient.FetchBilling(ctx, site)
	billingAvailable := err == nil
	billingError := ""
	if err != nil {
		billingError = err.Error()
		site = updated
		profileBilling, profileUpdated, profileErr := s.userClient.FetchProfile(ctx, site)
		if profileErr == nil {
			billing = profileBilling
			updated = profileUpdated
			site = updated
			billingAvailable = true
			billingError = ""
		} else {
			billingError = billingError + "; auth/me failed: " + profileErr.Error()
		}
	} else {
		site = updated
		if billing.RechargeRatio > 0 {
			site.RechargeRatioCNYPerUSD = billing.RechargeRatio
			site.RechargeRatioSource = "auto"
		}
	}
	ratio := site.RechargeRatioCNYPerUSD

	groups, updated, err := s.userClient.FetchGroups(ctx, site)
	if err != nil {
		return s.markSyncFailed(ctx, updated, err)
	}
	site = updated
	groupRecords := make([]domain.UpstreamGroup, 0, len(groups))
	for _, group := range groups {
		groupRecords = append(groupRecords, domain.UpstreamGroup{
			UpstreamSiteID:         site.ID,
			RemoteGroupID:          group.RemoteGroupID,
			Name:                   group.Name,
			Platform:               group.Platform,
			RateMultiplier:         group.RateMultiplier,
			RechargeRatioCNYPerUSD: ratio,
			UnitCostCNYPerUSD:      CalculateKeyCost(ratio, group.RateMultiplier),
			Status:                 group.Status,
		})
	}
	oldGroups, _ := s.store.ListUpstreamGroups(ctx, site.ID)
	if err := s.store.SaveUpstreamGroups(ctx, site.ID, groupRecords); err != nil {
		return SyncResult{}, err
	}
	s.emitGroupEvents(ctx, site, oldGroups, groupRecords, now)

	keys, updated, err := s.userClient.FetchAPIKeys(ctx, site)
	if err != nil {
		return s.markSyncFailed(ctx, updated, err)
	}
	site = updated
	keyRecords := make([]domain.UpstreamAPIKey, 0, len(keys))
	for _, key := range keys {
		prefix, suffix := keyPrefixSuffix(key.Key)
		keyRecords = append(keyRecords, domain.UpstreamAPIKey{
			UpstreamSiteID: site.ID,
			RemoteKeyID:    key.RemoteKeyID,
			Name:           key.Name,
			KeyPrefix:      prefix,
			KeySuffix:      suffix,
			RemoteGroupID:  key.RemoteGroupID,
			GroupName:      key.GroupName,
			Platform:       key.Platform,
			Status:         key.Status,
		})
	}
	oldKeys, _ := s.store.ListUpstreamAPIKeys(ctx, site.ID)
	if err := s.store.SaveUpstreamAPIKeys(ctx, site.ID, keyRecords); err != nil {
		return SyncResult{}, err
	}
	s.emitKeyEvents(ctx, site, oldKeys, keyRecords, now)

	if billingAvailable {
		if _, err := s.store.SaveUpstreamBalanceSnapshot(ctx, domain.UpstreamBalanceSnapshot{
			UpstreamSiteID:  site.ID,
			AvailableCredit: billing.AvailableCredit,
			Currency:        billing.Currency,
			Source:          balanceSnapshotSource(billing.Raw),
			CapturedAt:      now,
		}); err != nil {
			return SyncResult{}, err
		}
		if site.BalanceLowThreshold > 0 && billing.AvailableCredit <= site.BalanceLowThreshold {
			_, _ = s.store.SaveEvent(ctx, storage.EventRecord{
				SiteID:    site.ID,
				Level:     "warning",
				EventType: "upstream_balance_low",
				Title:     "上游余额偏低",
				Message:   fmt.Sprintf("当前余额 %.6f 已低于阈值 %.6f", billing.AvailableCredit, site.BalanceLowThreshold),
				CreatedAt: now,
			})
		}
	}

	site.LastSyncAt = &now
	site.LastSyncStatus = "success"
	site.LastSyncError = ""
	if !billingAvailable {
		site.LastSyncStatus = "partial_success"
		site.LastSyncError = "余额接口不可用：" + billingError
	}
	site.ConsecutiveSyncFailures = 0
	site.Status = "active"
	if site.SyncEnabled {
		next := now.Add(time.Duration(site.SyncIntervalSeconds) * time.Second)
		site.NextSyncAt = &next
	}
	if _, err := s.store.UpdateUpstreamSite(ctx, site); err != nil {
		return SyncResult{}, err
	}
	eventLevel := "info"
	eventTitle := "上游同步完成"
	eventMessage := fmt.Sprintf("已同步 %d 个分组、%d 个 API Key", len(groupRecords), len(keyRecords))
	if !billingAvailable {
		eventLevel = "warning"
		eventTitle = "上游同步部分完成"
		eventMessage = fmt.Sprintf("已同步 %d 个分组、%d 个 API Key，余额接口不可用", len(groupRecords), len(keyRecords))
	}
	_, _ = s.store.SaveEvent(ctx, storage.EventRecord{
		SiteID:    site.ID,
		Level:     eventLevel,
		EventType: "upstream_sync_completed",
		Title:     eventTitle,
		Message:   eventMessage,
		Payload: map[string]any{
			"group_count":   len(groupRecords),
			"api_key_count": len(keyRecords),
			"status":        site.LastSyncStatus,
		},
		CreatedAt: now,
	})
	return SyncResult{
		UpstreamSiteID:  site.ID,
		AvailableCredit: billing.AvailableCredit,
		GroupCount:      len(groupRecords),
		APIKeyCount:     len(keyRecords),
		SyncedAt:        now.Format(time.RFC3339),
	}, nil
}

func balanceSnapshotSource(raw map[string]any) string {
	if _, ok := raw["email"]; ok {
		return "auth_me"
	}
	if _, ok := raw["role"]; ok {
		return "auth_me"
	}
	return "billing"
}

func (s *SyncService) markSyncFailed(ctx context.Context, site domain.UpstreamSite, err error) (SyncResult, error) {
	now := time.Now()
	site.LastSyncAt = &now
	site.LastSyncStatus = "failed"
	site.LastSyncError = err.Error()
	site.ConsecutiveSyncFailures++
	backoff := time.Duration(1<<min(site.ConsecutiveSyncFailures, 6)) * time.Minute
	if backoff > time.Hour {
		backoff = time.Hour
	}
	next := now.Add(backoff)
	site.NextSyncAt = &next
	_, _ = s.store.UpdateUpstreamSite(ctx, site)
	_, _ = s.store.SaveEvent(ctx, storage.EventRecord{
		SiteID:    site.ID,
		Level:     "error",
		EventType: "upstream_sync_failed",
		Title:     "上游同步失败",
		Message:   err.Error(),
		CreatedAt: now,
	})
	return SyncResult{}, err
}

func (s *SyncService) emitGroupEvents(ctx context.Context, site domain.UpstreamSite, oldGroups, newGroups []domain.UpstreamGroup, now time.Time) {
	oldByID := map[string]domain.UpstreamGroup{}
	for _, group := range oldGroups {
		oldByID[group.RemoteGroupID] = group
	}
	newByID := map[string]domain.UpstreamGroup{}
	for _, group := range newGroups {
		newByID[group.RemoteGroupID] = group
		old, existed := oldByID[group.RemoteGroupID]
		if !existed {
			_, _ = s.store.SaveEvent(ctx, upstreamEvent(site.ID, "info", "upstream_group_added", "上游分组新增", group.Name, now))
			continue
		}
		if old.RateMultiplier != group.RateMultiplier {
			_, _ = s.store.SaveEvent(ctx, upstreamEvent(site.ID, "warning", "upstream_group_rate_changed", "上游分组倍率变化", group.Name, now))
		}
		if old.UnitCostCNYPerUSD != group.UnitCostCNYPerUSD {
			_, _ = s.store.SaveEvent(ctx, upstreamEvent(site.ID, "warning", "upstream_group_unit_cost_changed", "上游分组成本变化", group.Name, now))
		}
	}
	for _, group := range oldGroups {
		if _, ok := newByID[group.RemoteGroupID]; !ok {
			_, _ = s.store.SaveEvent(ctx, upstreamEvent(site.ID, "warning", "upstream_group_removed", "上游分组移除", group.Name, now))
		}
	}
}

func (s *SyncService) emitKeyEvents(ctx context.Context, site domain.UpstreamSite, oldKeys, newKeys []domain.UpstreamAPIKey, now time.Time) {
	oldByID := map[string]domain.UpstreamAPIKey{}
	for _, key := range oldKeys {
		oldByID[key.RemoteKeyID] = key
	}
	newByID := map[string]domain.UpstreamAPIKey{}
	for _, key := range newKeys {
		newByID[key.RemoteKeyID] = key
		old, existed := oldByID[key.RemoteKeyID]
		if !existed {
			_, _ = s.store.SaveEvent(ctx, upstreamEvent(site.ID, "info", "upstream_api_key_added", "上游密钥新增", key.Name, now))
			continue
		}
		if old.RemoteGroupID != key.RemoteGroupID {
			_, _ = s.store.SaveEvent(ctx, upstreamEvent(site.ID, "warning", "upstream_api_key_group_changed", "上游密钥分组变化", key.Name, now))
		}
	}
	for _, key := range oldKeys {
		if _, ok := newByID[key.RemoteKeyID]; !ok {
			_, _ = s.store.SaveEvent(ctx, upstreamEvent(site.ID, "warning", "upstream_api_key_removed", "上游密钥移除", key.Name, now))
		}
	}
}

func upstreamEvent(siteID, level, eventType, title, message string, now time.Time) storage.EventRecord {
	return storage.EventRecord{
		SiteID:    siteID,
		Level:     level,
		EventType: eventType,
		Title:     title,
		Message:   message,
		CreatedAt: now,
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
