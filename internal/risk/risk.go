// Package risk reconstructs initial risk from broker order evidence, never MAE.
package risk

import (
	"fmt"
	"sort"
	"strings"
	"tale-of-the-tape/internal/positions"
	"time"
)

// Order is one source observation. Raw includes its continuation rows. Prices
// and dollar risk use integer millionths, like canonical executions.
type Order struct {
	ID             int64      `json:"id,omitempty"`
	Account        string     `json:"-"`
	SourceSHA      string     `json:"source_sha"`
	SourceFile     string     `json:"source_file"`
	SourceRow      int        `json:"source_row"`
	Raw            [][]string `json:"raw"`
	PlacedAt       int64      `json:"placed_at"`
	Symbol         string     `json:"symbol"`
	Side           string     `json:"side"`
	Quantity       int64      `json:"quantity"`
	PositionEffect string     `json:"position_effect"`
	OrderType      string     `json:"order_type"`
	Price          int64      `json:"price"`
	StopPrice      int64      `json:"stop_price"`
	Status         string     `json:"status"`
	Replacement    string     `json:"replacement"`
	Warning        string     `json:"warning"`
}

type Initial struct {
	EntryLimitRisk  *int64  `json:"entry_limit_risk"`
	EntryLimitPrice int64   `json:"entry_limit_price"`
	EntryOrderIDs   []int64 `json:"entry_order_ids"`
	Status          string  `json:"status"`
	Reason          string  `json:"reason"`
	Method          string  `json:"method"`
	Dollars         *int64  `json:"dollars"`
	StopPrice       int64   `json:"stop_price"`
	EntryBasis      int64   `json:"entry_basis"`
	Quantity        int64   `json:"quantity"`
	StopPlacedAt    int64   `json:"stop_placed_at"`
	DelaySeconds    float64 `json:"delay_seconds"`
	OrderIDs        []int64 `json:"order_ids"`
	HasLaterAdds    bool    `json:"has_later_adds"`
}

// Derive requires an original protective order within 60 seconds of entry,
// before any exit, matching the actual opening inventory. The CSV lacks live
// cancellation timestamps and parent order IDs, so this is reconstructed
// evidence, not proof of a continuously active broker stop. Replacements are
// never substituted for an absent original stop. Unknown risk stays null.
func Derive(xs []positions.Execution, orders []Order) Initial {
	out := Initial{Status: "unavailable", Reason: "No original protective stop within 60 seconds of entry", Method: "first_protective_stop_v1", OrderIDs: []int64{}}
	if len(xs) == 0 {
		return out
	}
	xs = append([]positions.Execution(nil), xs...)
	sort.SliceStable(xs, func(i, j int) bool {
		if xs[i].At.Equal(xs[j].At) {
			return xs[i].Row < xs[j].Row
		}
		return xs[i].At.Before(xs[j].At)
	})
	first := xs[0]
	side := "sell"
	sign := int64(1)
	if first.Action == "sell" {
		side = "buy"
		sign = -1
	}
	var candidates []Order
	for _, o := range orders {
		if o.Account != first.Account || o.Symbol != first.Symbol || o.Side != side || o.PositionEffect != "TO CLOSE" || o.StopPrice <= 0 || o.Warning != "" {
			continue
		}
		if o.Status != "FILLED" && o.Status != "CANCELED" && o.Status != "WORKING" {
			continue
		}
		delta := o.PlacedAt - first.At.UnixMicro()
		if delta < 0 || delta > int64(60*time.Second/time.Microsecond) {
			continue
		}
		candidates = append(candidates, o)
	}
	if len(candidates) == 0 {
		return out
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].PlacedAt < candidates[j].PlacedAt })
	o := candidates[0]
	out.StopPlacedAt = o.PlacedAt
	out.DelaySeconds = float64(o.PlacedAt-first.At.UnixMicro()) / 1e6
	for _, v := range candidates {
		if v.PlacedAt != o.PlacedAt {
			break
		}
		out.OrderIDs = append(out.OrderIDs, v.ID)
		if v.StopPrice != o.StopPrice || v.Quantity != o.Quantity || v.Replacement != o.Replacement {
			out.Status = "ambiguous"
			out.Reason = "Conflicting earliest protective orders"
			return out
		}
	}
	if strings.TrimSpace(o.Replacement) != "" {
		out.Reason = "Earliest observed stop is a replacement; original stop is missing"
		return out
	}
	var quantity, notional int64
	for _, x := range xs {
		if x.At.UnixMicro() > o.PlacedAt {
			if x.Action == first.Action {
				out.HasLaterAdds = true
			}
			continue
		}
		if x.Action != first.Action {
			out.Status = "ambiguous"
			out.Reason = "Exit occurred before or in the same second as initial stop placement"
			return out
		}
		quantity += x.Quantity
		notional += x.Quantity * x.Price
	}
	if quantity != o.Quantity {
		out.Status = "ambiguous"
		out.Reason = fmt.Sprintf("Stop quantity %d differs from opening inventory %d", o.Quantity, quantity)
		return out
	}
	dollars := sign * (notional - quantity*o.StopPrice)
	if dollars <= 0 {
		out.Reason = "Earliest stop is at/through opening basis; initial downside cannot be recovered"
		return out
	}
	// A filled opening limit order can recover the pre-fill risk budget as
	// a separate value. It never replaces actual-fill initial R.
	var entries []Order
	for _, e := range orders {
		if e.Account == first.Account && e.Symbol == first.Symbol && e.Side == first.Action && e.PositionEffect == "TO OPEN" && e.Quantity == quantity && e.OrderType == "LMT" && e.Status == "FILLED" && e.Warning == "" && e.Price > 0 && e.PlacedAt <= first.At.UnixMicro() && first.At.UnixMicro()-e.PlacedAt <= 60_000_000 {
			entries = append(entries, e)
		}
	}
	if len(entries) > 0 {
		sort.SliceStable(entries, func(i, j int) bool { return entries[i].PlacedAt > entries[j].PlacedAt })
		e := entries[0]
		same := true
		for _, v := range entries {
			if v.PlacedAt != e.PlacedAt {
				break
			}
			if v.Price != e.Price {
				same = false
			}
			out.EntryOrderIDs = append(out.EntryOrderIDs, v.ID)
		}
		limitRisk := sign * quantity * (e.Price - o.StopPrice)
		if same && limitRisk > 0 {
			out.EntryLimitRisk = &limitRisk
			out.EntryLimitPrice = e.Price
		} else {
			out.EntryOrderIDs = nil
		}
	}
	out.Status = "reconstructed"
	out.Reason = "Actual opening fills to first original protective stop; excludes fees/slippage; later adds do not change initial R"
	out.Dollars = &dollars
	out.StopPrice = o.StopPrice
	out.EntryBasis = notional / quantity
	out.Quantity = quantity
	return out
}
