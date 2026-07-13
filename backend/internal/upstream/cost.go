package upstream

const (
	BalanceLevelUnknown   = "unknown"
	BalanceLevelOK        = "ok"
	BalanceLevelWarning   = "warning"
	BalanceLevelCritical  = "critical"
	BalanceLevelEmergency = "emergency"
)

type BurnRates struct {
	OneHour        float64
	SixHourAvg     float64
	TwentyFourHour float64
}

type BalanceETA struct {
	AvailableCredit float64 `json:"available_credit"`
	BurnRatePerHour float64 `json:"burn_rate_per_hour"`
	ETAHours        float64 `json:"eta_hours"`
	Level           string  `json:"level"`
}

func CalculateKeyCost(rechargeRatioCNYPerUSDT float64, groupRateMultiplier float64) float64 {
	if rechargeRatioCNYPerUSDT <= 0 || groupRateMultiplier <= 0 {
		return 0
	}
	return rechargeRatioCNYPerUSDT * groupRateMultiplier
}

func EstimateBalanceETA(availableCredit float64, rates BurnRates) BalanceETA {
	burnRate := 0.5*rates.OneHour + 0.3*rates.SixHourAvg + 0.2*rates.TwentyFourHour
	out := BalanceETA{
		AvailableCredit: availableCredit,
		BurnRatePerHour: burnRate,
		Level:           BalanceLevelUnknown,
	}
	if availableCredit < 0 {
		out.Level = BalanceLevelEmergency
		return out
	}
	if burnRate <= 0 {
		return out
	}
	out.ETAHours = availableCredit / burnRate
	out.Level = balanceLevel(out.ETAHours)
	return out
}

func balanceLevel(etaHours float64) string {
	switch {
	case etaHours <= 6:
		return BalanceLevelCritical
	case etaHours <= 24:
		return BalanceLevelWarning
	default:
		return BalanceLevelOK
	}
}
