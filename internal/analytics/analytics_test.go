package analytics

import (
	"math"
	"tale-of-the-tape/internal/positions"
	"testing"
)

func TestScratchAndKelly(t *testing.T) {
	x := []positions.RoundTrip{{Net: 100 * positions.Scale}, {Net: -50 * positions.Scale}, {Net: 0}}
	s := Calculate(x, .01, 2)
	if s.Wins != 1 || s.Losses != 1 || s.Scratches != 1 || s.ProfitFactor != 2 {
		t.Fatalf("%#v", s)
	}
	if s.RawKelly == nil {
		t.Fatal("expected Kelly")
	}
}

func TestInsufficientKellySampleRetainsPreliminaryValue(t *testing.T) {
	s := Calculate([]positions.RoundTrip{{Net: 100 * positions.Scale}, {Net: -50 * positions.Scale}}, .01, 30)
	if s.RawKelly != nil || s.HalfKelly != nil {
		t.Fatal("qualified Kelly must remain unavailable below the configured sample")
	}
	if s.PreliminaryRawKelly == nil || s.PreliminaryHalfKelly == nil {
		t.Fatal("expected explicitly preliminary Kelly values")
	}
	if s.KellySample != 2 || s.KellyMinimumSample != 30 {
		t.Fatalf("sample=%d minimum=%d", s.KellySample, s.KellyMinimumSample)
	}
}

func TestExtendedStatistics(t *testing.T) {
	s := Calculate([]positions.RoundTrip{
		{Net: 100 * positions.Scale, Entered: 100},
		{Net: -50 * positions.Scale, Entered: 50},
		{Net: 25 * positions.Scale, Entered: 25},
	}, .01, 30)
	if s.TotalVolume != 175 || s.AveragePerShare == nil || *s.AveragePerShare != 75.0/175.0 {
		t.Fatalf("volume=%d perShare=%v", s.TotalVolume, s.AveragePerShare)
	}
	if s.TradePnLStandardDeviation == nil || math.Abs(*s.TradePnLStandardDeviation-75) > 1e-9 {
		t.Fatalf("deviation=%v", s.TradePnLStandardDeviation)
	}
	if s.SystemQualityNumber != nil {
		t.Fatal("SQN must be unavailable below 30 trades")
	}
	if s.KRatio == nil {
		t.Fatal("expected K-ratio")
	}
}

func TestBayesianDailyExpectancy(t *testing.T) {
	p, lower, upper := BayesianDailyExpectancy([]float64{-1, 1})
	if p == nil || math.Abs(*p-.5) > 1e-12 {
		t.Fatalf("balanced probability=%v", p)
	}
	if lower == nil || upper == nil || *lower >= 0 || *upper <= 0 {
		t.Fatalf("credible interval=[%v,%v]", lower, upper)
	}
	p, _, _ = BayesianDailyExpectancy([]float64{10, 11, 12, 9, 13})
	if p == nil || *p <= .95 {
		t.Fatalf("positive probability=%v", p)
	}
}

func TestStudentTCDF(t *testing.T) {
	if got := studentTCDF(1, 1); math.Abs(got-.75) > 1e-12 {
		t.Fatalf("Cauchy CDF(1)=%g", got)
	}
	if got := studentTCDF(0, 10); got != .5 {
		t.Fatalf("CDF(0)=%g", got)
	}
}

func TestSQNUsesRiskAndCountsCoverage(t *testing.T) {
	small, large, zero, negative := int64(100*positions.Scale), int64(200*positions.Scale), int64(0), int64(-1)
	var trades []positions.RoundTrip
	for i := 0; i < 15; i++ {
		trades = append(trades, positions.RoundTrip{Net: 200 * positions.Scale, InitialRisk: &small}, positions.RoundTrip{Net: -100 * positions.Scale, InitialRisk: &large})
	}
	s := Calculate(trades, .01, 30)
	// Fifteen +2R and fifteen -0.5R trades: mean=.75, sample SD=1.25*sqrt(30/29).
	want := .6 * math.Sqrt(29)
	if s.SystemQualityNumber == nil || math.Abs(*s.SystemQualityNumber-want) > 1e-10 {
		t.Fatalf("SQN=%v want %v", s.SystemQualityNumber, want)
	}
	if s.DollarPnLQualityNumber == nil || math.Abs(*s.SystemQualityNumber-*s.DollarPnLQualityNumber) < .1 {
		t.Fatal("R and dollar scores must differ")
	}
	base := *s.SystemQualityNumber
	for _, risk := range []*int64{nil, &zero, &negative} {
		trades = append(trades, positions.RoundTrip{Net: 999 * positions.Scale, InitialRisk: risk})
	}
	s = Calculate(trades, .01, 30)
	if s.SQNRiskTrades != 30 || s.SQNMissingRiskTrades != 3 || *s.SystemQualityNumber != base || s.Total != 33 {
		t.Fatalf("coverage %+v", s)
	}
}
func TestSQNInsufficientAndConstantRiskReturns(t *testing.T) {
	risk := int64(100 * positions.Scale)
	trades := make([]positions.RoundTrip, 30)
	for i := range trades {
		trades[i] = positions.RoundTrip{Net: 100 * positions.Scale, InitialRisk: &risk}
	}
	if s := Calculate(trades, .01, 30); s.SystemQualityNumber != nil {
		t.Fatal("zero variance must be unavailable")
	}
	trades[0].Net = -100 * positions.Scale
	if s := Calculate(trades[:29], .01, 30); s.SystemQualityNumber != nil || s.SQNRiskTrades != 29 {
		t.Fatal("requires 30 risk observations")
	}
	s := Calculate(trades, .01, 30)
	if s.SystemQualityNumber == nil || math.Abs(*s.SystemQualityNumber-*s.DollarPnLQualityNumber) > 1e-10 {
		t.Fatal("constant risk should match dollar ratio")
	}
	for i := range trades {
		trades[i].InitialRisk = nil
	}
	if s := Calculate(trades, .01, 30); s.SystemQualityNumber != nil || s.DollarPnLQualityNumber == nil {
		t.Fatal("must not substitute dollar SQN for missing risk")
	}
}
