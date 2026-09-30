package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"tale-of-the-tape/internal/analytics"
	"tale-of-the-tape/internal/config"
	"tale-of-the-tape/internal/positions"
	"tale-of-the-tape/internal/risk"
	"tale-of-the-tape/internal/storage"
	"testing"
	"time"
)

func TestRiskReviewFiltersSharePopulation(t *testing.T) {
	ctx := context.Background()
	st, err := storage.Open(filepath.Join(t.TempDir(), "t.db"), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	at := time.Date(2026, 9, 1, 14, 0, 0, 0, time.UTC)
	var xs []positions.Execution
	for i, price := range []int64{8_500_000, 10_500_000, 12_500_000, 9_000_000} {
		start := at.Add(time.Duration(i) * time.Minute)
		xs = append(xs, positions.Execution{Account: "a", Symbol: "X", Action: "buy", Quantity: 100, Price: 10_000_000, At: start}, positions.Execution{Account: "a", Symbol: "X", Action: "sell", Quantity: 100, Price: price, At: start.Add(30 * time.Second)})
	}
	if _, _, err = st.Commit(ctx, "review", "review.csv", xs, nil); err != nil {
		t.Fatal(err)
	}
	for id := int64(1); id <= 3; id++ {
		d := int64(100_000_000)
		b, _ := json.Marshal(risk.Initial{Status: "reconstructed", Dollars: &d, HasLaterAdds: id == 1})
		if _, err = st.DB.Exec("INSERT INTO trade_initial_risk(round_trip_id,result) VALUES(?,?)", id, string(b)); err != nil {
			t.Fatal(err)
		}
		quality := "complete"
		if id == 2 {
			quality = "approximate"
		}
		if err = st.SaveExcursion(ctx, id, storage.Excursion{MFE: 300_000_000, MAE: -200_000_000, Completeness: quality}); err != nil {
			t.Fatal(err)
		}
	}
	tag, err := st.EnsureTradeTag(ctx, 1, "Untagged", "#ffffff")
	if err != nil {
		t.Fatal(err)
	}
	if err = st.SetTradeNote(ctx, 1, "untouched"); err != nil {
		t.Fatal(err)
	}
	h := New(config.Defaults(), st).Handler()
	for _, test := range []struct {
		filter string
		want   int
	}{
		{"", 4}, {"risk_coverage=known", 3}, {"risk_coverage=missing", 1}, {"management=adds", 1}, {"management=no_adds", 2},
		{"review=loss_beyond_1r", 1}, {"review=gave_back_1r", 1}, {"review=reached_2r_closed_below_1r", 1},
		{"r_bucket=2_to_3", 1}, {"r_bucket=near_flat", 0}, {fmt.Sprintf("tag_id=%d", tag.ID), 1}, {"untagged=1", 3},
	} {
		query := "?start=2026-09-01&end=2026-09-01&" + test.filter
		var found []storage.Trade
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/trades"+query, nil))
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		json.Unmarshal(w.Body.Bytes(), &found)
		if len(found) != test.want {
			t.Fatal(test, len(found))
		}
		w = httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/analytics/r-review"+query, nil))
		var review analytics.RReview
		json.Unmarshal(w.Body.Bytes(), &review)
		if review.Total != test.want {
			t.Fatal(test, review)
		}
		w = httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/analytics/summary"+query, nil))
		var summary analytics.Summary
		json.Unmarshal(w.Body.Bytes(), &summary)
		if summary.Total != test.want || summary.SQNRiskTrades != review.Known {
			t.Fatal(test, summary)
		}
	}
	for _, filter := range []string{"review=bogus", "risk_coverage=bogus", "management=bogus", "r_bucket=bogus", "tag_id=-1"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/trades?"+filter, nil))
		if w.Code != 400 {
			t.Fatal(filter, w.Code)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/analytics/breakdowns", nil))
	var groups map[string][]breakdown
	json.Unmarshal(w.Body.Bytes(), &groups)
	if len(groups["tag"]) != 2 {
		t.Fatal("literal Untagged tag must not merge with untagged trades", w.Body.String())
	}
	tr, _, err := st.Trade(ctx, 1)
	if err != nil || tr.Note != "untouched" || len(tr.Tags) != 1 {
		t.Fatal("read-only review changed journal", err)
	}
}
