package risk

import (
	"tale-of-the-tape/internal/positions"
	"testing"
	"time"
)

func TestInitialRiskEvidence(t *testing.T) {
	at := time.Date(2026, 9, 1, 13, 30, 0, 0, time.UTC)
	xs := []positions.Execution{{Account: "a", Symbol: "XYZ", Action: "buy", Quantity: 100, Price: 10_000_000, At: at}, {Account: "a", Symbol: "XYZ", Action: "buy", Quantity: 100, Price: 11_000_000, At: at.Add(time.Minute)}, {Account: "a", Symbol: "XYZ", Action: "sell", Quantity: 200, Price: 12_000_000, At: at.Add(2 * time.Minute)}}
	o := Order{ID: 1, Account: "a", Symbol: "XYZ", Side: "sell", Quantity: 100, PositionEffect: "TO CLOSE", PlacedAt: at.Add(2 * time.Second).UnixMicro(), StopPrice: 5_000_000, Status: "CANCELED"}
	got := Derive(xs, []Order{o})
	if got.Dollars == nil || *got.Dollars != 500_000_000 || !got.HasLaterAdds {
		t.Fatalf("initial fills must remain denominator: %+v", got)
	}
	replacement := o
	replacement.ID = 2
	replacement.PlacedAt += 10_000_000
	replacement.StopPrice = 10_000_000
	replacement.Replacement = "RE #1"
	got = Derive(xs, []Order{replacement, o})
	if got.Dollars == nil || *got.Dollars != 500_000_000 {
		t.Fatalf("replacement altered initial risk: %+v", got)
	}
	got = Derive(xs, []Order{replacement})
	if got.Dollars != nil {
		t.Fatal("missing original inferred from replacement")
	}
	conflict := o
	conflict.StopPrice = 6_000_000
	got = Derive(xs, []Order{o, conflict})
	if got.Status != "ambiguous" || got.Dollars != nil {
		t.Fatal(got)
	}
	dup := o
	dup.ID = 3
	got = Derive(xs, []Order{o, dup})
	if got.Dollars == nil || len(got.OrderIDs) != 2 {
		t.Fatal(got)
	}
	o.Quantity = 200
	got = Derive(xs, []Order{o})
	if got.Status != "ambiguous" {
		t.Fatal(got)
	}
	o.Quantity = 100
	o.Status = "REJECTED"
	if Derive(xs, []Order{o}).Dollars != nil {
		t.Fatal("rejected stop used")
	}
	o.Status = "CANCELED"
	o.Account = "another"
	if Derive(xs, []Order{o}).Dollars != nil {
		t.Fatal("account crossed")
	}
}
func TestShortPartialFills(t *testing.T) {
	at := time.Now().Truncate(time.Second)
	xs := []positions.Execution{{Account: "a", Symbol: "X", Action: "sell", Quantity: 40, Price: 20_000_000, At: at}, {Account: "a", Symbol: "X", Action: "sell", Quantity: 60, Price: 19_000_000, At: at}}
	o := Order{Account: "a", Symbol: "X", Side: "buy", Quantity: 100, PositionEffect: "TO CLOSE", PlacedAt: at.Add(time.Second).UnixMicro(), StopPrice: 25_000_000, Status: "FILLED"}
	got := Derive(xs, []Order{o})
	if got.Dollars == nil || *got.Dollars != 560_000_000 || got.EntryBasis != 19_400_000 {
		t.Fatal(got)
	}
	o.PlacedAt = at.Add(61 * time.Second).UnixMicro()
	if Derive(xs, []Order{o}).Dollars != nil {
		t.Fatal("late stop used as initial")
	}
}

func TestEntryLimitRiskIsSeparateFromFilledRisk(t *testing.T) {
	at := time.Now().Truncate(time.Second)
	xs := []positions.Execution{{Account: "a", Symbol: "X", Action: "buy", Quantity: 100, Price: 9_000_000, At: at}}
	stop := Order{ID: 1, Account: "a", Symbol: "X", Side: "sell", Quantity: 100, PositionEffect: "TO CLOSE", PlacedAt: at.Add(time.Second).UnixMicro(), StopPrice: 5_000_000, Status: "CANCELED"}
	entry := Order{ID: 2, Account: "a", Symbol: "X", Side: "buy", Quantity: 100, PositionEffect: "TO OPEN", PlacedAt: at.Add(-time.Second).UnixMicro(), Price: 10_000_000, OrderType: "LMT", Status: "FILLED"}
	r := Derive(xs, []Order{stop, entry})
	if r.Dollars == nil || *r.Dollars != 400_000_000 || r.EntryLimitRisk == nil || *r.EntryLimitRisk != 500_000_000 {
		t.Fatal(r)
	}
}
