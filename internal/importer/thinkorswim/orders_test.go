package thinkorswim

import (
	"testing"
	"time"
)

func TestOrderContinuationAndProvenance(t *testing.T) {
	// Entirely synthetic order history; do not copy broker statement rows.
	data := []byte("Account Statement for TEST\nAccount Order History\nNotes,,Time Placed,Spread,Side,Qty,Pos Effect,Symbol,Exp,Strike,Type,PRICE,,TIF,Status\n,,2/3/25 10:15:02,STOCK,SELL,-40,TO CLOSE,TEST,,,STOCK,~,MKT,DAY,CANCELED\n,,,,,,,,,,,18.00,STP,STD,\n,,2/3/25 10:20:03,STOCK,SELL,-40,TO CLOSE,TEST,,,STOCK,~,MKT,DAY,CANCELED\n,,,RE #123,,,,,,,,19.25,STP,STD,\nAccount Trade History\n")
	loc, _ := time.LoadLocation("America/New_York")
	r := Parse(data, loc)
	if len(r.Orders) != 2 {
		t.Fatalf("%+v", r)
	}
	a, b := r.Orders[0], r.Orders[1]
	if a.StopPrice != 18_000_000 || a.Quantity != 40 || a.SourceRow != 4 || len(a.Raw) != 2 || a.Account != "TEST" || a.Warning != "" {
		t.Fatalf("%+v", a)
	}
	if b.Replacement != "RE #123" || b.StopPrice != 19_250_000 || b.Symbol != "TEST" {
		t.Fatalf("%+v", b)
	}
	if a.PlacedAt != time.Date(2025, 2, 3, 15, 15, 2, 0, time.UTC).UnixMicro() {
		t.Fatal("timezone")
	}
	orphan := ParseOrders([]byte("Account Order History\n,,,,,,,,,,,12.00,STP,STD,\n"), loc, "a")
	if len(orphan) != 1 || orphan[0].Warning == "" || len(orphan[0].Raw) != 1 {
		t.Fatal(orphan)
	}
}
