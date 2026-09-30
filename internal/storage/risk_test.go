package storage

import (
	"context"
	"path/filepath"
	"tale-of-the-tape/internal/positions"
	"tale-of-the-tape/internal/risk"
	"testing"
	"time"
)

func TestDuplicateImportBackfillsRiskWithoutChangingJournal(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "t.db"), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	at := time.Now().Truncate(time.Second)
	xs := []positions.Execution{{Account: "a", Symbol: "X", Action: "buy", Quantity: 100, Price: 10_000_000, At: at}, {Account: "a", Symbol: "X", Action: "sell", Quantity: 100, Price: 11_000_000, At: at.Add(time.Minute)}}
	_, _, err = s.Commit(ctx, "sha", "x.csv", xs, nil)
	if err != nil {
		t.Fatal(err)
	}
	ts, _ := s.Trades(ctx, time.Time{}, time.Time{})
	id := ts[0].ID
	if err = s.SetTradeNote(ctx, id, "preserve"); err != nil {
		t.Fatal(err)
	}
	tag, err := s.EnsureTradeTag(ctx, id, "setup", "#ffffff")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SaveExcursion(ctx, id, Excursion{MFE: 100_000_000, MAE: -50_000_000, Source: "nbbo", Completeness: "complete"}); err != nil {
		t.Fatal(err)
	}
	orders := []risk.Order{{SourceSHA: "source", SourceFile: "x.csv", SourceRow: 4, Account: "a", Symbol: "X", Side: "sell", PositionEffect: "TO CLOSE", Quantity: 100, StopPrice: 5_000_000, Status: "CANCELED", PlacedAt: at.Add(time.Second).UnixMicro()}}
	_, n, err := s.Commit(ctx, "sha", "x.csv", xs, nil, orders)
	if err != nil || n != 0 {
		t.Fatalf("%d %v", n, err)
	}
	if err = s.BackfillOrders(ctx, orders); err != nil {
		t.Fatal(err)
	}
	var count int
	s.DB.QueryRow("SELECT count(*) FROM broker_orders").Scan(&count)
	if count != 1 {
		t.Fatal(count)
	}
	tr, _, err := s.Trade(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if tr.Note != "preserve" || len(tr.Tags) != 1 || tr.Tags[0].ID != tag.ID || tr.Excursion == nil || tr.Excursion.MFE != 100_000_000 || tr.InitialRisk == nil || tr.InitialRisk.Dollars == nil || *tr.InitialRisk.Dollars != 500_000_000 {
		t.Fatalf("%+v", tr)
	}
	if _, _, err = s.Commit(ctx, "overlap", "overlap.csv", xs, nil, orders); err != nil {
		t.Fatal(err)
	}
	tr, _, err = s.Trade(ctx, id)
	if err != nil || tr.Note != "preserve" {
		t.Fatal(err, tr)
	}
}
