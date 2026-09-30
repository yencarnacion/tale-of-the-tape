package risk

// Metrics uses the fixed actual-fill opening risk. Excursions describe the
// historical position path, not an achievable exit or a stop violation.
type Metrics struct {
	NetR             float64  `json:"net_r"`
	MFER             *float64 `json:"mfe_r"`
	MAER             *float64 `json:"mae_r"`
	GivebackR        *float64 `json:"giveback_r"`
	Capture          *float64 `json:"capture"`
	HasLaterAdds     bool     `json:"has_later_adds"`
	ExcursionQuality string   `json:"excursion_quality"`
	Flags            []string `json:"flags"`
}

func Review(initial *Initial, net int64, mfe, mae *int64, quality string) *Metrics {
	if initial == nil || initial.Status != "reconstructed" || initial.Dollars == nil || *initial.Dollars <= 0 {
		return nil
	}
	denominator := float64(*initial.Dollars)
	out := &Metrics{NetR: float64(net) / denominator, HasLaterAdds: initial.HasLaterAdds, Flags: []string{}}
	if out.NetR < -1 {
		out.Flags = append(out.Flags, "loss_beyond_1r")
	}
	if out.HasLaterAdds {
		out.Flags = append(out.Flags, "later_adds")
	}
	if mfe != nil && mae != nil && (quality == "complete" || quality == "approximate") && *mfe >= net && *mae <= net {
		hi, lo, giveback := float64(*mfe)/denominator, float64(*mae)/denominator, float64(*mfe-net)/denominator
		out.MFER = &hi
		out.MAER = &lo
		out.GivebackR = &giveback
		out.ExcursionQuality = quality
		if *mfe > 0 {
			capture := float64(net) / float64(*mfe)
			out.Capture = &capture
		}
		if quality == "complete" {
			if hi > 0 && giveback >= 1 {
				out.Flags = append(out.Flags, "gave_back_1r")
			}
			if hi >= 2 && out.NetR < 1 {
				out.Flags = append(out.Flags, "reached_2r_closed_below_1r")
			}
		}
	}
	return out
}

func (m *Metrics) HasFlag(flag string) bool {
	if m == nil {
		return false
	}
	for _, f := range m.Flags {
		if f == flag {
			return true
		}
	}
	return false
}

// Bucket boundaries also drive the server filter and clickable dashboard bins.
func OutcomeBucket(r float64) string {
	switch {
	case r < -1:
		return "below_minus_1"
	case r < -.25:
		return "minus_1_to_minus_quarter"
	case r < .25:
		return "near_flat"
	case r < 1:
		return "quarter_to_1"
	case r < 2:
		return "1_to_2"
	case r < 3:
		return "2_to_3"
	default:
		return "3_plus"
	}
}
