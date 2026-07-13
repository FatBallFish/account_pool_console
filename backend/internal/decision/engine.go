package decision

import (
	"sort"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/health"
)

const (
	ModeShadow         = "shadow"
	ModeStabilityFirst = "stability_first"
	ModeCostFirst      = "cost_first"

	ActionPriorityRebalance = "priority_rebalance"
	ActionPriorityDown      = "priority_down"
	ActionTempUnschedulable = "temp_unschedulable"
	ActionDisable           = "disable"
	ActionRecover           = "recover"
)

type Policy struct {
	Mode                         string
	DegradedPriority             int
	SuspectPriority              int
	EjectedPriority              int
	TempUnschedulableTTL         time.Duration
	HealthyPriorityBuckets       []int
	ProbeFailureStatusCodes      []int
	MinPriorityDeltaForRebalance int
}

func DefaultPolicy() Policy {
	return Policy{
		Mode:                         ModeStabilityFirst,
		DegradedPriority:             80,
		SuspectPriority:              90,
		EjectedPriority:              90,
		TempUnschedulableTTL:         5 * time.Minute,
		HealthyPriorityBuckets:       []int{10, 20, 40, 60},
		ProbeFailureStatusCodes:      []int{401, 402, 403, 408, 409, 429, 500, 502, 503, 504, 529},
		MinPriorityDeltaForRebalance: 5,
	}
}

type Engine struct {
	policy Policy
}

func NewEngine(policy Policy) *Engine {
	if policy.Mode == "" {
		policy = DefaultPolicy()
	}
	if policy.TempUnschedulableTTL <= 0 {
		policy.TempUnschedulableTTL = DefaultPolicy().TempUnschedulableTTL
	}
	if len(policy.HealthyPriorityBuckets) == 0 {
		policy.HealthyPriorityBuckets = DefaultPolicy().HealthyPriorityBuckets
	}
	return &Engine{policy: policy}
}

type Plan struct {
	SiteID    string    `json:"site_id"`
	Mode      string    `json:"mode"`
	CreatedAt time.Time `json:"created_at"`
	Actions   []Action  `json:"actions"`
}

type Action struct {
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

func (e *Engine) BuildShadowPlan(siteID string, accounts []domain.AccountMirror, healthResults map[int64]health.Result) Plan {
	return e.BuildShadowPlanWithCosts(siteID, accounts, healthResults, nil)
}

func (e *Engine) BuildShadowPlanWithCosts(siteID string, accounts []domain.AccountMirror, healthResults map[int64]health.Result, costs map[int64]float64) Plan {
	if e == nil {
		e = NewEngine(DefaultPolicy())
	}
	plan := Plan{
		SiteID:    siteID,
		Mode:      ModeShadow,
		CreatedAt: time.Now(),
		Actions:   []Action{},
	}

	for _, account := range accounts {
		result, ok := healthResults[account.RemoteID]
		if !ok {
			continue
		}
		if action, should := e.actionForAccount(account, result); should {
			plan.Actions = append(plan.Actions, action)
		}
	}
	plan.Actions = append(plan.Actions, e.rebalanceHealthy(accounts, healthResults, costs)...)
	sort.SliceStable(plan.Actions, func(i, j int) bool {
		return actionRank(plan.Actions[i].ActionType) < actionRank(plan.Actions[j].ActionType)
	})
	return plan
}

func (e *Engine) actionForAccount(account domain.AccountMirror, result health.Result) (Action, bool) {
	switch result.HealthState {
	case "disabled":
		return Action{
			AccountID:       account.RemoteID,
			AccountName:     account.Name,
			Platform:        account.Platform,
			ActionType:      ActionDisable,
			Reason:          "account is disabled or unschedulable",
			CurrentPriority: account.Priority,
			TargetPriority:  account.Priority,
			Signals:         []string{result.Source},
		}, true
	case "ejected":
		return Action{
			AccountID:       account.RemoteID,
			AccountName:     account.Name,
			Platform:        account.Platform,
			ActionType:      ActionTempUnschedulable,
			Reason:          "health score reached ejected range",
			CurrentPriority: account.Priority,
			TargetPriority:  e.policy.EjectedPriority,
			TTLSeconds:      int(e.policy.TempUnschedulableTTL.Seconds()),
			Signals:         []string{result.Source},
		}, true
	case "suspect":
		return e.priorityAction(account, ActionPriorityDown, e.policy.SuspectPriority, "health score reached suspect range", result.Source)
	case "degraded":
		return e.priorityAction(account, ActionPriorityDown, e.policy.DegradedPriority, "health score reached degraded range", result.Source)
	default:
		return Action{}, false
	}
}

func (e *Engine) rebalanceHealthy(accounts []domain.AccountMirror, healthResults map[int64]health.Result, costs map[int64]float64) []Action {
	healthy := make([]domain.AccountMirror, 0, len(accounts))
	for _, account := range accounts {
		result, ok := healthResults[account.RemoteID]
		if !ok || result.HealthState != "healthy" {
			continue
		}
		healthy = append(healthy, account)
	}
	sort.SliceStable(healthy, func(i, j int) bool {
		return e.accountLess(healthy[i], healthy[j], healthResults, costs)
	})
	actions := make([]Action, 0, len(healthy))
	for i, account := range healthy {
		target := e.bucketPriority(i, len(healthy))
		if abs(account.Priority-target) < e.policy.MinPriorityDeltaForRebalance {
			continue
		}
		action, should := e.priorityAction(account, ActionPriorityRebalance, target, "healthy account priority rebalance", healthResults[account.RemoteID].Source)
		if should {
			actions = append(actions, action)
		}
	}
	return actions
}

func (e *Engine) accountLess(left domain.AccountMirror, right domain.AccountMirror, healthResults map[int64]health.Result, costs map[int64]float64) bool {
	leftScore := healthResults[left.RemoteID].Score
	rightScore := healthResults[right.RemoteID].Score
	leftCost, leftHasCost := costs[left.RemoteID]
	rightCost, rightHasCost := costs[right.RemoteID]
	if e.policy.Mode == ModeCostFirst && leftHasCost && rightHasCost && leftCost != rightCost {
		return leftCost < rightCost
	}
	if leftScore != rightScore {
		return leftScore > rightScore
	}
	if leftHasCost && rightHasCost && leftCost != rightCost {
		return leftCost < rightCost
	}
	return left.RemoteID < right.RemoteID
}

func (e *Engine) priorityAction(account domain.AccountMirror, actionType string, targetPriority int, reason string, signal string) (Action, bool) {
	if account.Priority == targetPriority {
		return Action{}, false
	}
	return Action{
		AccountID:       account.RemoteID,
		AccountName:     account.Name,
		Platform:        account.Platform,
		ActionType:      actionType,
		Reason:          reason,
		CurrentPriority: account.Priority,
		TargetPriority:  targetPriority,
		Signals:         []string{signal},
	}, true
}

func (e *Engine) bucketPriority(index, total int) int {
	buckets := e.policy.HealthyPriorityBuckets
	if len(buckets) == 0 {
		buckets = DefaultPolicy().HealthyPriorityBuckets
	}
	if total <= 1 {
		return buckets[0]
	}
	ratio := float64(index+1) / float64(total)
	bucketIndex := int(ratio*float64(len(buckets))+0.999999) - 1
	if bucketIndex < 0 {
		bucketIndex = 0
	}
	if bucketIndex >= len(buckets) {
		bucketIndex = len(buckets) - 1
	}
	return buckets[bucketIndex]
}

func actionRank(actionType string) int {
	switch actionType {
	case ActionDisable:
		return 1
	case ActionTempUnschedulable:
		return 2
	case ActionPriorityDown:
		return 3
	case ActionPriorityRebalance:
		return 4
	case ActionRecover:
		return 5
	default:
		return 99
	}
}

func abs(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
