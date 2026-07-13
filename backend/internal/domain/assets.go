package domain

import "time"

const DefaultStabilityScore = 70.0

type AssetSnapshot struct {
	Accounts []AccountAsset
	Groups   []GroupAsset
}

type AccountAsset struct {
	RemoteID                int64
	Name                    string
	Email                   string
	Platform                string
	Type                    string
	Status                  string
	Schedulable             bool
	Priority                int
	RateMultiplier          float64
	GroupIDs                []int64
	AvailableModels         []string
	TempUnschedulableUntil  *time.Time
	TempUnschedulableReason string
}

type GroupAsset struct {
	RemoteID       int64
	Name           string
	Platform       string
	RateMultiplier float64
	Status         string
}

type Inventory struct {
	Accounts           []AccountMirror
	Groups             []GroupMirror
	AccountGroupHealth []AccountGroupHealth
	Platforms          map[string]PlatformSummary
}

type AccountMirror struct {
	RemoteID                int64
	Name                    string
	Email                   string
	Platform                string
	Type                    string
	Status                  string
	Schedulable             bool
	Priority                int
	RateMultiplier          float64
	GroupIDs                []int64
	AvailableModels         []string
	TempUnschedulableUntil  *time.Time
	TempUnschedulableReason string
	StabilityScore          float64
	HealthState             string
}

type GroupMirror struct {
	RemoteID       int64
	Name           string
	Platform       string
	RateMultiplier float64
	Status         string
}

type AccountGroupHealth struct {
	AccountID          int64
	AccountName        string
	GroupID            int64
	GroupName          string
	Platform           string
	Score              float64
	HealthState        string
	CostCNYPerUSD      float64
	RecentErrorCount   int
	RecentSuccessCount int
	ProbeSuccessRate   float64
}

type PlatformSummary struct {
	Platform              string
	AccountCount          int
	SchedulableCount      int
	AbnormalCount         int
	AverageStabilityScore float64
}

func BuildInventory(snapshot AssetSnapshot) Inventory {
	inventory := Inventory{
		Accounts:           make([]AccountMirror, 0, len(snapshot.Accounts)),
		Groups:             make([]GroupMirror, 0, len(snapshot.Groups)),
		AccountGroupHealth: make([]AccountGroupHealth, 0),
		Platforms:          map[string]PlatformSummary{},
	}

	groupByID := map[int64]GroupMirror{}
	for _, group := range snapshot.Groups {
		mirror := GroupMirror{
			RemoteID:       group.RemoteID,
			Name:           group.Name,
			Platform:       group.Platform,
			RateMultiplier: group.RateMultiplier,
			Status:         group.Status,
		}
		inventory.Groups = append(inventory.Groups, mirror)
		groupByID[mirror.RemoteID] = mirror
	}

	scoreTotals := map[string]float64{}
	for _, account := range snapshot.Accounts {
		mirror := AccountMirror{
			RemoteID:                account.RemoteID,
			Name:                    account.Name,
			Email:                   account.Email,
			Platform:                account.Platform,
			Type:                    account.Type,
			Status:                  account.Status,
			Schedulable:             account.Schedulable,
			Priority:                account.Priority,
			RateMultiplier:          account.RateMultiplier,
			GroupIDs:                append([]int64(nil), account.GroupIDs...),
			AvailableModels:         append([]string(nil), account.AvailableModels...),
			TempUnschedulableUntil:  account.TempUnschedulableUntil,
			TempUnschedulableReason: account.TempUnschedulableReason,
			StabilityScore:          DefaultStabilityScore,
			HealthState:             initialHealthState(account.Status, account.Schedulable),
		}
		inventory.Accounts = append(inventory.Accounts, mirror)
		for _, groupID := range mirror.GroupIDs {
			group, ok := groupByID[groupID]
			if !ok {
				group = GroupMirror{RemoteID: groupID, Platform: mirror.Platform}
			}
			inventory.AccountGroupHealth = append(inventory.AccountGroupHealth, AccountGroupHealth{
				AccountID:     mirror.RemoteID,
				AccountName:   mirror.Name,
				GroupID:       groupID,
				GroupName:     group.Name,
				Platform:      group.Platform,
				Score:         mirror.StabilityScore,
				HealthState:   mirror.HealthState,
				CostCNYPerUSD: group.RateMultiplier,
			})
		}

		summary := inventory.Platforms[account.Platform]
		summary.Platform = account.Platform
		summary.AccountCount++
		if account.Schedulable && account.Status == "active" {
			summary.SchedulableCount++
		} else {
			summary.AbnormalCount++
		}
		scoreTotals[account.Platform] += mirror.StabilityScore
		summary.AverageStabilityScore = scoreTotals[account.Platform] / float64(summary.AccountCount)
		inventory.Platforms[account.Platform] = summary
	}

	return inventory
}

func initialHealthState(status string, schedulable bool) string {
	if status == "active" && schedulable {
		return "healthy"
	}
	return "disabled"
}
