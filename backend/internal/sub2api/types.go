package sub2api

import (
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/health"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

type Config struct {
	BaseURL    string
	AdminToken string
	PageSize   int
}

type AssetSnapshot = domain.AssetSnapshot
type AccountAsset = domain.AccountAsset
type GroupAsset = domain.GroupAsset
type PassiveSignalQuery = health.PassiveSignalQuery
type PassiveSignals = map[int64]health.Signals
type BalanceSample = storage.BalanceSampleRecord

type envelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type paginatedData struct {
	Items    any   `json:"items"`
	Total    int64 `json:"total"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Pages    int   `json:"pages"`
}

type accountDTO struct {
	ID                      int64      `json:"id"`
	Name                    string     `json:"name"`
	Email                   string     `json:"email"`
	Platform                string     `json:"platform"`
	Type                    string     `json:"type"`
	Status                  string     `json:"status"`
	Schedulable             bool       `json:"schedulable"`
	Priority                int        `json:"priority"`
	RateMultiplier          float64    `json:"rate_multiplier"`
	GroupIDs                []int64    `json:"group_ids"`
	TempUnschedulableUntil  *time.Time `json:"temp_unschedulable_until"`
	TempUnschedulableReason string     `json:"temp_unschedulable_reason"`
}

type groupDTO struct {
	ID             int64   `json:"id"`
	Name           string  `json:"name"`
	Platform       string  `json:"platform"`
	RateMultiplier float64 `json:"rate_multiplier"`
	Status         string  `json:"status"`
}

type usageLogDTO struct {
	ID           int64      `json:"id"`
	AccountID    int64      `json:"account_id"`
	DurationMS   *int       `json:"duration_ms"`
	FirstTokenMS *int       `json:"first_token_ms"`
	CreatedAt    *time.Time `json:"created_at"`
}

type opsErrorDTO struct {
	ID         int64      `json:"id"`
	AccountID  *int64     `json:"account_id"`
	StatusCode int        `json:"status_code"`
	CreatedAt  *time.Time `json:"created_at"`
}

type usageStatsDTO struct {
	RemainingBalanceCredits      *float64 `json:"remaining_balance_credits"`
	RemainingSubscriptionCredits *float64 `json:"remaining_subscription_credits"`
	TotalActualCost              float64  `json:"total_actual_cost"`
	TodayActualCost              float64  `json:"today_actual_cost"`
}
