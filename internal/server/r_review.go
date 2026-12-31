package server

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"tale-of-the-tape/internal/analytics"
	"tale-of-the-tape/internal/risk"
	"tale-of-the-tape/internal/storage"
	"time"
)

func reviewForTrades(trades []storage.Trade, loc *time.Location) analytics.RReview {
	observations := make([]analytics.RObservation, 0, len(trades))
	for _, t := range trades {
		observations = append(observations, analytics.RObservation{ID: t.ID, Day: time.UnixMicro(t.ExitAt).In(loc).Format("2006-01-02"), Net: t.Net, Metrics: t.RiskMetrics})
	}
	return analytics.CalculateRReview(observations)
}
func validateReviewFilters(q url.Values) error {
	for key, allowed := range map[string][]string{
		"risk_coverage": {"", "known", "missing"},
		"management":    {"", "adds", "no_adds"},
		"review":        {"", "loss_beyond_1r", "gave_back_1r", "reached_2r_closed_below_1r"},
		"r_bucket":      {"", "below_minus_1", "minus_1_to_minus_quarter", "near_flat", "quarter_to_1", "1_to_2", "2_to_3", "3_plus"},
		"untagged":      {"", "1"},
	} {
		value := q.Get(key)
		valid := false
		for _, v := range allowed {
			if value == v {
				valid = true
			}
		}
		if !valid {
			return fmt.Errorf("invalid %s filter", key)
		}
	}
	if v := q.Get("with_tag"); v != "" {
		if id, err := strconv.ParseInt(v, 10, 64); err != nil || id < 1 {
			return fmt.Errorf("invalid companion tag")
		}
	}
	if v := q.Get("tag_id"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id < 1 {
			return fmt.Errorf("invalid tag_id")
		}
	}
	return nil
}
func matchesReviewFilters(t storage.Trade, q url.Values) bool {
	m := t.RiskMetrics
	if q.Get("risk_coverage") == "known" && m == nil || q.Get("risk_coverage") == "missing" && m != nil {
		return false
	}
	if management := q.Get("management"); management != "" {
		if m == nil {
			return false
		}
		if (management == "adds") != m.HasLaterAdds {
			return false
		}
	}
	if flag := q.Get("review"); flag != "" && !m.HasFlag(flag) {
		return false
	}
	if bucket := q.Get("r_bucket"); bucket != "" && (m == nil || risk.OutcomeBucket(m.NetR) != bucket) {
		return false
	}
	if q.Get("untagged") == "1" && len(t.Tags) > 0 {
		return false
	}
	for _, filter := range []string{"tag_id", "with_tag"} {
		if id := q.Get(filter); id != "" {
			matched := false
			for _, tag := range t.Tags {
				if strconv.FormatInt(tag.ID, 10) == id {
					matched = true
				}
			}
			if !matched {
				return false
			}
		}
	}
	return true
}
func (s *Server) rReview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		bad(w, "method_not_allowed", "Method not allowed.", 405)
		return
	}
	trades, err := s.filteredTrades(r)
	if err != nil {
		bad(w, "invalid_filter", err.Error(), 400)
		return
	}
	loc, _ := time.LoadLocation(s.cfg.App.Timezone)
	jsonOut(w, reviewForTrades(trades, loc))
}
