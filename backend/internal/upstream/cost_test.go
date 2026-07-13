package upstream

import (
	"math"
	"testing"
)

func TestKeyCostUsesRechargeRatioAndGroupMultiplier(t *testing.T) {
	t.Parallel()

	cost := CalculateKeyCost(7.2, 0.18)
	if math.Abs(cost-1.296) > 0.000001 {
		t.Fatalf("cost = %.6f, want 1.296", cost)
	}
}

func TestBalanceETAUsesWeightedBurnRate(t *testing.T) {
	t.Parallel()

	result := EstimateBalanceETA(100, BurnRates{
		OneHour:        10,
		SixHourAvg:     6,
		TwentyFourHour: 2,
	})
	if math.Abs(result.BurnRatePerHour-7.2) > 0.000001 {
		t.Fatalf("burn rate = %.6f, want 7.2", result.BurnRatePerHour)
	}
	if math.Abs(result.ETAHours-13.888888) > 0.0001 {
		t.Fatalf("eta = %.6f, want about 13.888888", result.ETAHours)
	}
	if result.Level != BalanceLevelWarning {
		t.Fatalf("level = %q, want warning", result.Level)
	}
}

func TestBalanceETAMarksInsufficientData(t *testing.T) {
	t.Parallel()

	result := EstimateBalanceETA(100, BurnRates{})
	if result.Level != BalanceLevelUnknown || result.ETAHours != 0 {
		t.Fatalf("result = %+v, want unknown with zero eta", result)
	}
}
