package storage

import (
	"context"
	"testing"
	"time"

	"tale-of-the-tape/internal/positions"
)

func TestBookSharesAndPreservesTags(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/book.db"
	s, err := Open(path, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	at := time.Date(2026, 2, 18, 15, 0, 0, 0, time.UTC)
	_, _, err = s.Commit(ctx, "book-test", "test.csv", []positions.Execution{
		{Account: "test", Symbol: "AAPL", Action: "buy", Quantity: 1, Price: 10 * positions.Scale, At: at, Row: 1},
		{Account: "test", Symbol: "AAPL", Action: "sell", Quantity: 1, Price: 11 * positions.Scale, At: at.Add(time.Minute), Row: 2},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tag, err := s.EnsureTradeTag(ctx, 1, "Opening drive", "#58a6ff")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetTradeNote(ctx, 1, "Keep my journal"); err != nil {
		t.Fatal(err)
	}
	if err = s.SetDayNote(ctx, "2026-02-18", "Keep my day note"); err != nil {
		t.Fatal(err)
	}
	entry, created, err := s.AddBookEntry(ctx, BookEntry{Ticker: "AAPL", Date: "2026-02-18", Time: "09:45", Tag: "opening drive", URL: "http://localhost:8081/api/open-chart/AAPL/2026-02-18/0945"})
	if err != nil || !created || entry.TagID != tag.ID || entry.Tag != tag.Name {
		t.Fatalf("save: %+v %v %v", entry, created, err)
	}
	duplicate, created, err := s.AddBookEntry(ctx, entry)
	if err != nil || created || duplicate.ID != entry.ID || duplicate.CreatedAt != entry.CreatedAt {
		t.Fatalf("duplicate: %+v %v %v", duplicate, created, err)
	}
	if err = s.DeleteTag(ctx, tag.ID); err == nil {
		t.Fatal("deleted a tag referenced by a chart")
	}
	trade, _, err := s.Trade(ctx, 1)
	if err != nil || len(trade.Tags) != 1 || trade.Note != "Keep my journal" {
		t.Fatalf("trade changed: %+v %v", trade, err)
	}
	if note, err := s.DayNote(ctx, "2026-02-18"); err != nil || note != "Keep my day note" {
		t.Fatalf("day changed: %s %v", note, err)
	}
	if err = s.RemoveTradeTag(ctx, 1, tag.ID); err != nil {
		t.Fatal(err)
	}
	// Every existing orphan-tag cleanup must retain chart-only tags.
	if err = s.BulkTradeTags(ctx, []int64{1}, nil, "set"); err != nil {
		t.Fatal(err)
	}
	if err = s.SetTrade(ctx, 1, "Keep my journal", nil); err != nil {
		t.Fatal(err)
	}
	tags, err := s.Tags(ctx)
	if err != nil || len(tags) != 1 || tags[0].ID != tag.ID {
		t.Fatalf("lost chart-only tag: %+v %v", tags, err)
	}
	if err = s.UpdateTag(ctx, tag.ID, "Morning drive", "#58a6ff", false); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := s.BookEntries(ctx)
	if err != nil || len(entries) != 1 || entries[0].ID != entry.ID || entries[0].Tag != "Morning drive" {
		t.Fatalf("reopen/rename: %+v %v", entries, err)
	}
	shared, err := s.EnsureTradeTag(ctx, 1, "morning drive", "#58a6ff")
	if err != nil || shared.ID != tag.ID {
		t.Fatalf("reuse: %+v %v", shared, err)
	}
}
