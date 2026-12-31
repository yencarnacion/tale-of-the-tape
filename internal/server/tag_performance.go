package server

import (
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"tale-of-the-tape/internal/analytics"
	"tale-of-the-tape/internal/positions"
	"tale-of-the-tape/internal/storage"
)

type tagStats struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	Color     string   `json:"color"`
	Count     int      `json:"count"`
	Days      int      `json:"days"`
	Wins      int      `json:"wins"`
	Losses    int      `json:"losses"`
	Scratches int      `json:"scratches"`
	Pending   int      `json:"pending_costs"`
	Net       float64  `json:"net"`
	WinRate   *float64 `json:"win_rate"`
	Low       float64  `json:"low"`
	High      float64  `json:"high"`
	EV        float64  `json:"ev"`
	Decisive  float64  `json:"decisive_ev"`
	OtherEV   *float64 `json:"other_ev"`
	PF        *float64 `json:"profit_factor"`
	AvgWin    float64  `json:"avg_win"`
	AvgLoss   float64  `json:"avg_loss"`
	AverageR  *float64 `json:"average_r"`
	Known     int      `json:"known_risk"`
}
type tagGroup struct {
	storage.Tag
	days    map[string]bool
	rows    []positions.RoundTrip
	pending int
}

func (g *tagGroup) add(t storage.Trade, day string) {
	if g.days == nil {
		g.days = map[string]bool{}
	}
	g.days[day] = true
	if t.YTT != nil && !t.YTT.Statement {
		g.pending++
	}
	g.rows = append(g.rows, positions.RoundTrip{Net: t.Net, InitialRisk: initialRiskForAnalytics(t)})
}
func (g *tagGroup) stats(tol float64) tagStats {
	s := analytics.Calculate(g.rows, tol, 30)
	v := tagStats{ID: g.ID, Name: g.Name, Color: g.Color, Days: len(g.days), Count: s.Total, Wins: s.Wins, Losses: s.Losses, Scratches: s.Scratches, Net: s.Net, EV: s.Average, Decisive: s.Expectancy, WinRate: s.WinRate, AvgWin: s.AverageWinner, AvgLoss: s.AverageLoser, Pending: g.pending, AverageR: s.AverageR, Known: s.SQNRiskTrades}
	if s.Losses > 0 {
		v.PF = &s.ProfitFactor
	}
	if s.WinRate != nil {
		// Wilson interval for the observed win fraction (scratches count in N).
		const z = 1.959963984540054
		n, p := float64(s.Total), *s.WinRate
		m := p + z*z/(2*n)
		half := z * math.Sqrt((p*(1-p)+z*z/(4*n))/n)
		v.Low = math.Max(0, (m-half)/(1+z*z/n))
		v.High = math.Min(1, (m+half)/(1+z*z/n))
	}
	return v
}
func (s *Server) tagPerformance(w http.ResponseWriter, r *http.Request) {
	ts, err := s.filteredTrades(r)
	if err != nil {
		bad(w, "invalid_filter", err.Error(), 400)
		return
	}
	loc, _ := time.LoadLocation(s.cfg.App.Timezone)
	all := tagGroup{Tag: storage.Tag{Name: "All selected trades"}}
	byID := map[int64]*tagGroup{}
	months := map[string]*tagGroup{}
	for _, t := range ts {
		day := time.UnixMicro(t.ExitAt).In(loc).Format("2006-01-02")
		all.add(t, day)
		month := day[:7]
		if months[month] == nil {
			months[month] = &tagGroup{Tag: storage.Tag{Name: month}}
		}
		months[month].add(t, day)
		tags := t.Tags
		if len(tags) == 0 {
			tags = []storage.Tag{{Name: "Untagged", Color: "#8b949e"}}
		}
		for _, tag := range tags {
			if byID[tag.ID] == nil {
				byID[tag.ID] = &tagGroup{Tag: tag}
			}
			byID[tag.ID].add(t, day)
		}
	}
	tol := s.cfg.Import.ScratchTolerance
	total := all.stats(tol)
	rows := make([]tagStats, 0, len(byID))
	for _, g := range byID {
		v := g.stats(tol)
		if total.Count > v.Count {
			other := (total.Net - v.Net) / float64(total.Count-v.Count)
			v.OtherEV = &other
		}
		rows = append(rows, v)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Count != rows[j].Count {
			return rows[i].Count > rows[j].Count
		}
		return strings.ToLower(rows[i].Name) < strings.ToLower(rows[j].Name)
	})
	monthly := make([]tagStats, 0, len(months))
	for _, group := range months {
		monthly = append(monthly, group.stats(tol))
	}
	sort.Slice(monthly, func(i, j int) bool { return monthly[i].Name > monthly[j].Name })
	jsonOut(w, map[string]any{"all": total, "rows": rows, "monthly": monthly, "tolerance": tol})
}
