package storage

const (
	balanceLevelUnknown   = "unknown"
	balanceLevelOK        = "ok"
	balanceLevelWarning   = "warning"
	balanceLevelCritical  = "critical"
	balanceLevelEmergency = "emergency"
)

type burnRates struct {
	oneHour        float64
	sixHourAvg     float64
	twentyFourHour float64
}

type balanceETA struct {
	BurnRatePerHour float64
	ETAHours        float64
	Level           string
}

func calculateKeyCost(rechargeRatioCNYPerUSDT float64, groupRateMultiplier float64) float64 {
	if rechargeRatioCNYPerUSDT <= 0 || groupRateMultiplier <= 0 {
		return 0
	}
	return rechargeRatioCNYPerUSDT * groupRateMultiplier
}

func estimateBalanceETA(availableCredit float64, rates burnRates) balanceETA {
	burnRate := 0.5*rates.oneHour + 0.3*rates.sixHourAvg + 0.2*rates.twentyFourHour
	out := balanceETA{
		BurnRatePerHour: burnRate,
		Level:           balanceLevelUnknown,
	}
	if availableCredit < 0 {
		out.Level = balanceLevelEmergency
		return out
	}
	if burnRate <= 0 {
		return out
	}
	out.ETAHours = availableCredit / burnRate
	switch {
	case out.ETAHours <= 6:
		out.Level = balanceLevelCritical
	case out.ETAHours <= 24:
		out.Level = balanceLevelWarning
	default:
		out.Level = balanceLevelOK
	}
	return out
}
