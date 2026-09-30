package analytics

import (
	"math"
	"tale-of-the-tape/internal/risk"
	"testing"
)

func TestRiskReviewCoverageAndDailyReconciliation(t *testing.T) {
	denominator := int64(100)
	initial := &risk.Initial{Status: "reconstructed", Dollars: &denominator}
	hi, lo := int64(200), int64(-150)
	out := CalculateRReview([]RObservation{
		{ID: 1, Day: "2026-09-03", Net: 200, Metrics: risk.Review(initial, 200, &hi, &lo, "complete")},
		{ID: 2, Day: "2026-09-01", Net: -100, Metrics: risk.Review(initial, -100, &hi, &lo, "approximate")},
		{ID: 3, Day: "2026-09-02", Net: 999},
		{ID: 4, Day: "2026-09-03", Net: 0, Metrics: risk.Review(initial, 0, nil, nil, "")},
	})
	if out.Known != 3 || out.Missing != 1 || out.KnownNet != 100 || out.MissingNet != 999 || *out.TotalR != 1 || *out.MedianR != 0 {
		t.Fatalf("%+v", out)
	}
	if out.ExcursionTrades != 1 || out.ApproximateExcursionTrades != 1 || *out.AverageMFER != 2 {
		t.Fatal("quality coverage", out)
	}
	if len(out.Days) != 3 || *out.Days[0].CumulativeR != -1 || out.Days[1].CumulativeR != nil || out.Days[1].NetR != nil || *out.Days[2].CumulativeR != 1 {
		t.Fatal(out.Days)
	}
	var count int
	var total float64
	for _, b := range out.Distribution {
		count += b.Count
		total += b.TotalR
	}
	if count != out.Known || math.Abs(total-*out.TotalR) > 1e-9 {
		t.Fatal("bin reconciliation")
	}
	empty := CalculateRReview([]RObservation{{Day: "2026-09-01", Net: 99}})
	if empty.TotalR != nil || empty.MedianR != nil || empty.AverageWinnerR != nil || empty.Known != 0 {
		t.Fatal("unknown must not become zero R")
	}
}
