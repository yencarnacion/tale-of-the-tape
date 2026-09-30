package risk

import "testing"

func TestReviewNormalizesAndQualifiesEvidence(t *testing.T) {
	dollars := int64(500_000_000)
	hi, lo := int64(1_000_000_000), int64(-700_000_000)
	initial := &Initial{Status: "reconstructed", Dollars: &dollars, HasLaterAdds: true}
	m := Review(initial, -600_000_000, &hi, &lo, "complete")
	if m.NetR != -1.2 || *m.MFER != 2 || *m.MAER != -1.4 || *m.GivebackR != 3.2 || *m.Capture != -.6 {
		t.Fatalf("%+v", m)
	}
	for _, flag := range []string{"loss_beyond_1r", "later_adds", "gave_back_1r", "reached_2r_closed_below_1r"} {
		if !m.HasFlag(flag) {
			t.Fatal(flag)
		}
	}
	approximate := Review(initial, -600_000_000, &hi, &lo, "approximate")
	if approximate.MFER == nil || approximate.HasFlag("gave_back_1r") || approximate.HasFlag("reached_2r_closed_below_1r") {
		t.Fatal("approximate data must not drive opportunity flags")
	}
	if Review(nil, 0, &hi, &lo, "complete") != nil {
		t.Fatal("missing risk")
	}
	initial.Status = "ambiguous"
	if Review(initial, 0, &hi, &lo, "complete") != nil {
		t.Fatal("ambiguous risk")
	}
	initial.Status = "reconstructed"
	dollars = 0
	if Review(initial, 0, &hi, &lo, "complete") != nil {
		t.Fatal("zero risk")
	}
}
func TestReviewBoundariesAndMissingExcursion(t *testing.T) {
	dollars := int64(100)
	initial := &Initial{Status: "reconstructed", Dollars: &dollars}
	if Review(initial, -100, nil, nil, "").HasFlag("loss_beyond_1r") {
		t.Fatal("exactly -1R is not beyond -1R")
	}
	hi, lo := int64(-10), int64(-200)
	m := Review(initial, -150, &hi, &lo, "complete")
	if m.Capture != nil || m.HasFlag("gave_back_1r") {
		t.Fatal("negative MFE is not profit giveback")
	}
	hi = 10
	m = Review(initial, 20, &hi, &lo, "complete")
	if m.MFER != nil {
		t.Fatal("invalid extrema must not be shown")
	}
	for _, test := range []struct {
		r   float64
		key string
	}{{-1.01, "below_minus_1"}, {-1, "minus_1_to_minus_quarter"}, {-.25, "near_flat"}, {0, "near_flat"}, {.25, "quarter_to_1"}, {1, "1_to_2"}, {2, "2_to_3"}, {3, "3_plus"}} {
		if got := OutcomeBucket(test.r); got != test.key {
			t.Fatal(test, got)
		}
	}
}
