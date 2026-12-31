package storage

import (
	"context"
	"fmt"
	"testing"
	"time"

	"tale-of-the-tape/internal/importer"
	"tale-of-the-tape/internal/journalwire"
	"tale-of-the-tape/internal/positions"
)

func sampleDay() journalwire.Day {
	at := time.Date(2025, 1, 13, 14, 45, 0, 123000000, time.UTC)
	intent := fmt.Sprintf("%032x", 10)
	d := journalwire.Day{Date: "2025-01-13", Format: journalwire.Format, Mode: "live", Reviews: map[string]journalwire.Review{}, Contexts: map[string]journalwire.Context{}, DayNote: journalwire.Review{Note: "Journal day", Revision: 1}}
	for i, q := range []int64{5, 5, -15, 5} {
		// Identical opening fills, a reversal and a short cover.
		x := journalwire.Fill{Key: fmt.Sprintf("%032x", i+1), Symbol: "XYZ", Price: []int64{50, 50, 51, 52}[i] * positions.Scale, Quantity: q, At: at.Add([]time.Duration{0, 0, time.Minute, 2 * time.Minute}[i]).UnixMicro()}
		if i < 2 {
			x.Intent = intent
		}
		d.Fills = append(d.Fills, x)
	}
	d.Reviews[d.Fills[0].Key] = journalwire.Review{Note: "Entry note", Reviewed: true, Revision: 1, Tags: []journalwire.Tag{{Name: "Fashionably Late", Color: "#113355"}, {Name: "Patience", Color: "#334455"}}}
	d.Reviews[d.Fills[2].Key] = journalwire.Review{Revision: 1, Tags: []journalwire.Tag{{Name: "Breakdown", Color: "#551133"}}}
	d.Contexts[intent] = journalwire.Context{Action: "LONG_B", Original: 49 * positions.Scale, Stops: []journalwire.Stop{{At: at.Add(time.Second).UnixMicro(), Order: fmt.Sprintf("%032x", 88), Price: 49 * positions.Scale, Quantity: 10, State: "ACTIVE"}}}
	return d
}
func commitY(t *testing.T, s *Store, d journalwire.Day) int {
	t.Helper()
	b, e := journalwire.Encode(d)
	if e != nil {
		t.Fatal(e)
	}
	p, e := importer.ParseBytes("sample.zip", b, time.UTC)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.CheckImport(context.Background(), p.SHA256, p.Executions, p.Journal); e != nil {
		t.Fatal(e)
	}
	_, n, e := s.CommitImport(context.Background(), p.SHA256, "sample.zip", p.Executions, nil, p.Journal, true, p.Orders)
	if e != nil {
		t.Fatal(e)
	}
	return n
}
func TestJournalReconciliation(t *testing.T) {
	for _, first := range []bool{false, true} {
		t.Run(fmt.Sprint("statementFirst=", first), func(t *testing.T) {
			ctx := context.Background()
			s, e := Open(t.TempDir()+"/test.db", time.Second)
			if e != nil {
				t.Fatal(e)
			}
			defer s.Close()
			d := sampleDay()
			statement := importer.JournalExecutions(d)
			for i := range statement {
				x := &statement[i]
				x.Account = "A"
				x.At = x.At.Truncate(time.Second)
				x.Row += 10
				if i == 2 {
					x.Fees = 150000
				}
			}
			importStatement := func(want int) {
				_, n, e := s.CommitImport(ctx, "statement", "test.csv", statement, nil, nil, true, nil)
				if e != nil || n != want {
					t.Fatalf("statement added %d: %v", n, e)
				}
			}
			if first {
				importStatement(4)
			} else if commitY(t, s, d) != 4 {
				t.Fatal("initial import")
			}
			trades, e := s.Trades(ctx, time.Time{}, time.Time{})
			if e != nil || len(trades) != 2 {
				t.Fatal(e, len(trades))
			}
			id := trades[1].ID
			if e = s.SetTradeNote(ctx, id, "Local note"); e != nil {
				t.Fatal(e)
			}
			if e = s.SetDayNote(ctx, d.Date, "Local day"); e != nil {
				t.Fatal(e)
			}
			if _, e = s.EnsureTradeTag(ctx, id, "Local", "#005511"); e != nil {
				t.Fatal(e)
			}
			if first {
				if commitY(t, s, d) != 0 {
					t.Fatal("doubled")
				}
			} else {
				importStatement(0)
			}
			if commitY(t, s, d) != 0 {
				t.Fatal("duplicate YTT fills")
			}
			importStatement(0)
			v := d.Reviews[d.Fills[0].Key]
			v.Tags = []journalwire.Tag{{Name: "FASHIONABLY LATE", Color: "#ffffff"}, {Name: "New", Color: "#334411"}}
			v.Revision++
			v.Note = "Updated"
			d.Reviews[d.Fills[0].Key] = v
			if commitY(t, s, d) != 0 {
				t.Fatal("updated review added fills")
			}
			ts, e := s.Trades(ctx, time.Time{}, time.Time{})
			if e != nil || len(ts) != 2 {
				t.Fatal(e)
			}
			a, b := ts[1], ts[0]
			if a.ID != id || a.Note != "Local note" || len(a.Tags) != 4 || len(b.Tags) != 1 || b.Tags[0].Name != "Breakdown" || a.YTT == nil || !a.YTT.Statement || a.YTT.Review.Note != "Updated" {
				t.Fatalf("lost review %+v %+v", a, b)
			}
			if a.Net != 9900000 || b.Net != -5050000 {
				t.Fatal(a.Net, b.Net)
			}
			if a.InitialRisk == nil || a.InitialRisk.Dollars == nil || *a.InitialRisk.Dollars != 10000000 {
				t.Fatalf("risk %+v", a.InitialRisk)
			}
			if n, _ := s.DayNote(ctx, d.Date); n != "Local day" {
				t.Fatal(n)
			}
			if n, _ := s.JournalDayNote(ctx, d.Date); n != "Journal day" {
				t.Fatal(n)
			}
			_, xs, e := s.Trade(ctx, id)
			if e != nil || xs[2].Fees != 100000 {
				t.Fatal(e, xs)
			}
			statement[1].Quantity++
			if _, _, e = s.Commit(ctx, "conflict", "bad.csv", statement, nil); e == nil {
				t.Fatal("accepted conflict")
			}
			if tr, _, e := s.Trade(ctx, id); e != nil || tr.Note != "Local note" || len(tr.Tags) != 4 {
				t.Fatal("partial write")
			}
		})
	}
}
func TestOpenJournalLaterCloses(t *testing.T) {
	s, e := Open(t.TempDir()+"/test.db", time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	d := sampleDay()
	first := d
	first.Fills = d.Fills[:3]
	if commitY(t, s, first) != 3 {
		t.Fatal("missing executions")
	}
	ts, e := s.Trades(context.Background(), time.Time{}, time.Time{})
	if e != nil || len(ts) != 1 {
		t.Fatal(e)
	}
	if commitY(t, s, d) != 1 {
		t.Fatal("missing cover")
	}
	ts, e = s.Trades(context.Background(), time.Time{}, time.Time{})
	if e != nil || len(ts) != 2 || len(ts[0].Tags) != 1 {
		t.Fatal(e)
	}
}
func TestJournalRiskRejectsPlansReplacementsAndLateEvidence(t *testing.T) {
	d := sampleDay()
	xs := positions.Build(importer.JournalExecutions(d))[0].Executions
	c := d.Contexts[d.Fills[0].Intent]
	good := c.Stops[0]
	for _, test := range []string{"plan", "pending", "late", "replacement", "exit", "wrong qty"} {
		st := good
		switch test {
		case "pending":
			st.State = "STOP_PENDING"
		case "late":
			st.At += 61000000
		case "exit":
			st.At = d.Fills[2].At
		case "wrong qty":
			st.Quantity = 7
		}
		c.Stops = []journalwire.Stop{st}
		if test == "plan" {
			c.Stops = nil
		}
		if test == "replacement" {
			old := st
			old.Order = "another"
			old.State = "STOP_PENDING"
			c.Stops = []journalwire.Stop{old, st}
		}
		if _, ok := journalRisk(xs, c); ok {
			t.Fatal(test)
		}
	}
}

func TestJournalPreservesObservationsAndRepricesLegs(t *testing.T) {
	ctx := context.Background()
	s, e := Open(t.TempDir()+"/test.db", time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	d := sampleDay()
	if commitY(t, s, d) != 4 {
		t.Fatal("first import")
	}
	d.Fills[2].Fees = 150000
	d.Fills[2].CostObserved = true
	if commitY(t, s, d) != 0 {
		t.Fatal("repriced as new trade")
	}
	// Older data has no stop history, fees or latest tags.
	old := sampleDay()
	old.Contexts = nil
	old.Reviews = nil
	old.DayNote = journalwire.Review{}
	if commitY(t, s, old) != 0 {
		t.Fatal("stale journal")
	}
	ts, e := s.Trades(ctx, time.Time{}, time.Time{})
	if e != nil || len(ts) != 2 || ts[1].Net != 9900000 || ts[0].Net != -5050000 || len(ts[1].Tags) != 2 || len(ts[1].YTT.Entry.Stops) != 1 || ts[1].InitialRisk.Dollars == nil {
		t.Fatal("lost risk, fees or annotations", e)
	}
	st := importer.JournalExecutions(d)
	for i := range st {
		st[i].Account = "A"
		st[i].Fees = 0
	}
	if _, _, e = s.Commit(ctx, "unchecked", "statement.csv", st, nil); e == nil {
		t.Fatal("unconfirmed cross-source commit")
	}
	if _, _, e = s.CommitImport(ctx, "confirmed", "statement.csv", st, nil, nil, true, nil); e != nil {
		t.Fatal(e)
	}
	v := d.Reviews[d.Fills[0].Key]
	v.Revision++
	v.Note = "Revised"
	d.Reviews[d.Fills[0].Key] = v
	if check, e := s.CheckImport(ctx, "next", importer.JournalExecutions(d), &d); e != nil || check.Reconciled != 0 {
		t.Fatal("already linked", e)
	}
	if commitY(t, s, d) != 0 {
		t.Fatal("duplicate")
	}
	ts, e = s.Trades(ctx, time.Time{}, time.Time{})
	if e != nil || ts[1].Net != 10000000 || ts[0].Net != -5000000 || ts[1].YTT.Review.Note != "Revised" {
		t.Fatal("did not retain statement fees", e)
	}
}

func TestReviewSurvivesOpenRefreshAndConflicts(t *testing.T) {
	s, e := Open(t.TempDir()+"/test.db", time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	first := sampleDay()
	first.Fills = first.Fills[:3]
	commitY(t, s, first)
	last := sampleDay()
	delete(last.Reviews, last.Fills[2].Key)
	commitY(t, s, last)
	ctx := context.Background()
	ts, e := s.Trades(ctx, time.Time{}, time.Time{})
	if e != nil || len(ts) != 2 || len(ts[0].Tags) != 1 || ts[0].Tags[0].Name != "Breakdown" {
		t.Fatal("review missing", e)
	}
	last.DayNote.Note = "Conflicting edit"
	if _, _, e = s.CommitImport(ctx, "conflict", "review.zip", importer.JournalExecutions(last), nil, &last, false); e == nil {
		t.Fatal("accepted conflicting note")
	}
	if note, e := s.JournalDayNote(ctx, last.Date); e != nil || note != "Journal day" {
		t.Fatal("day note lost")
	}
}
