package analytics

import (
	"sort"
	"tale-of-the-tape/internal/risk"
)

type RObservation struct {
	ID      int64
	Day     string
	Net     int64
	Metrics *risk.Metrics
}
type RBin struct {
	Key    string  `json:"key"`
	Label  string  `json:"label"`
	Count  int     `json:"count"`
	TotalR float64 `json:"total_r"`
}
type RDay struct {
	Date        string   `json:"date"`
	Total       int      `json:"total"`
	Known       int      `json:"known"`
	NetR        *float64 `json:"net_r"`
	CumulativeR *float64 `json:"cumulative_r"`
}
type RReview struct {
	Total                      int      `json:"total"`
	Known                      int      `json:"known"`
	Missing                    int      `json:"missing"`
	KnownNet                   int64    `json:"known_net"`
	MissingNet                 int64    `json:"missing_net"`
	TotalR                     *float64 `json:"total_r"`
	MedianR                    *float64 `json:"median_r"`
	AverageWinnerR             *float64 `json:"average_winner_r"`
	AverageLoserR              *float64 `json:"average_loser_r"`
	ExcursionTrades            int      `json:"excursion_trades"`
	ApproximateExcursionTrades int      `json:"approximate_excursion_trades"`
	AverageMFER                *float64 `json:"average_mfe_r"`
	AverageMAER                *float64 `json:"average_mae_r"`
	LaterAdds                  int      `json:"later_adds"`
	LossBeyond1R               int      `json:"loss_beyond_1r"`
	GaveBack1R                 int      `json:"gave_back_1r"`
	Reached2RClosedBelow1R     int      `json:"reached_2r_closed_below_1r"`
	Distribution               []RBin   `json:"distribution"`
	Days                       []RDay   `json:"days"`
}

func CalculateRReview(observations []RObservation) RReview {
	out := RReview{Total: len(observations), Days: []RDay{}, Distribution: []RBin{
		{Key: "below_minus_1", Label: "Below −1R"},
		{Key: "minus_1_to_minus_quarter", Label: "−1R to <−0.25R"},
		{Key: "near_flat", Label: "−0.25R to <+0.25R"},
		{Key: "quarter_to_1", Label: "+0.25R to <+1R"},
		{Key: "1_to_2", Label: "+1R to <+2R"},
		{Key: "2_to_3", Label: "+2R to <+3R"},
		{Key: "3_plus", Label: "+3R and above"},
	}}
	var values, wins, losses, mfes, maes []float64
	days := map[string]*RDay{}
	for _, o := range observations {
		d := days[o.Day]
		if d == nil {
			d = &RDay{Date: o.Day}
			days[o.Day] = d
		}
		d.Total++
		m := o.Metrics
		if m == nil {
			out.Missing++
			out.MissingNet += o.Net
			continue
		}
		out.Known++
		out.KnownNet += o.Net
		values = append(values, m.NetR)
		d.Known++
		if d.NetR == nil {
			d.NetR = floatPtr(0)
		}
		*d.NetR += m.NetR
		if m.NetR > 0 {
			wins = append(wins, m.NetR)
		} else if m.NetR < 0 {
			losses = append(losses, m.NetR)
		}
		if m.HasFlag("later_adds") {
			out.LaterAdds++
		}
		if m.HasFlag("loss_beyond_1r") {
			out.LossBeyond1R++
		}
		if m.HasFlag("gave_back_1r") {
			out.GaveBack1R++
		}
		if m.HasFlag("reached_2r_closed_below_1r") {
			out.Reached2RClosedBelow1R++
		}
		if m.ExcursionQuality == "complete" && m.MFER != nil && m.MAER != nil {
			out.ExcursionTrades++
			mfes = append(mfes, *m.MFER)
			maes = append(maes, *m.MAER)
		}
		if m.ExcursionQuality == "approximate" {
			out.ApproximateExcursionTrades++
		}
		for i := range out.Distribution {
			if out.Distribution[i].Key == risk.OutcomeBucket(m.NetR) {
				out.Distribution[i].Count++
				out.Distribution[i].TotalR += m.NetR
				break
			}
		}
	}
	mean := func(v []float64) *float64 {
		if len(v) == 0 {
			return nil
		}
		var sum float64
		for _, x := range v {
			sum += x
		}
		return floatPtr(sum / float64(len(v)))
	}
	if len(values) > 0 {
		var sum float64
		for _, v := range values {
			sum += v
		}
		out.TotalR = &sum
		out.MedianR = floatPtr(median(values))
	}
	out.AverageWinnerR = mean(wins)
	out.AverageLoserR = mean(losses)
	out.AverageMFER = mean(mfes)
	out.AverageMAER = mean(maes)
	for _, d := range days {
		out.Days = append(out.Days, *d)
	}
	sort.Slice(out.Days, func(i, j int) bool { return out.Days[i].Date < out.Days[j].Date })
	// Unknown-only days remain gaps. Cumulative R sums known-risk trades only.
	var cumulative float64
	for i := range out.Days {
		if out.Days[i].NetR != nil {
			cumulative += *out.Days[i].NetR
			out.Days[i].CumulativeR = floatPtr(cumulative)
		}
	}
	return out
}
