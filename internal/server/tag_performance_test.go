package server

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"tale-of-the-tape/internal/config"
	"tale-of-the-tape/internal/journalwire"
	"tale-of-the-tape/internal/positions"
	"tale-of-the-tape/internal/storage"
)

func TestTagPerformanceCohorts(t *testing.T) {
	ctx := context.Background()
	db, e := storage.Open(t.TempDir()+"/tags.db", time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	var xs []positions.Execution
	day := time.Date(2025, 7, 1, 14, 0, 0, 0, time.UTC)
	for i, pl := range []int64{5000000, -2000000, 0, 1000000, -3000000} {
		at := day.Add(time.Duration(i) * time.Hour)
		if i == 4 {
			at = day.AddDate(0, 0, 2)
		}
		xs = append(xs, positions.Execution{Symbol: "XYZ", Action: "buy", Quantity: 1, Price: 10000000, At: at}, positions.Execution{Symbol: "XYZ", Action: "sell", Quantity: 1, Price: 10000000 + pl, At: at.Add(time.Minute)})
	}
	if _, _, e = db.Commit(ctx, "test", "test.csv", xs, nil); e != nil {
		t.Fatal(e)
	}
	ts, e := db.Trades(ctx, time.Time{}, time.Time{})
	if e != nil || len(ts) != 5 {
		t.Fatal(e)
	}
	for _, tr := range ts {
		if tr.Net != 1000000 {
			if _, e = db.EnsureTradeTag(ctx, tr.ID, "Fashionably Late", "#123456"); e != nil {
				t.Fatal(e)
			}
		}
		if tr.Net < 0 {
			if _, e = db.EnsureTradeTag(ctx, tr.ID, "Breakdown", "#123456"); e != nil {
				t.Fatal(e)
			}
		}
	}
	h := New(config.Defaults(), db).Handler()
	get := func(q string) (tagStats, []tagStats) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/analytics/tags?"+q, nil))
		var r struct {
			All     tagStats
			Rows    []tagStats
			Monthly []tagStats
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &r) != nil {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		var n int
		var net float64
		for _, m := range r.Monthly {
			n += m.Count
			net += m.Net
		}
		if n != r.All.Count || math.Abs(net-r.All.Net) > 1e-8 {
			t.Fatal("monthly reconciliation", r)
		}
		return r.All, r.Rows
	}
	all, rows := get("start=2025-07-01&end=2025-07-01")
	if all.Count != 4 || all.Net != 4 || len(rows) != 3 {
		t.Fatal(all, rows)
	}
	v := rows[0]
	if v.Name != "Fashionably Late" || v.Count != 3 || v.Days != 1 || v.Scratches != 1 || v.Wins != 1 || v.Losses != 1 || v.EV != 1 || v.Decisive != 1.5 || *v.WinRate != 1.0/3 || *v.PF != 2.5 || v.AverageR != nil || *v.OtherEV != 1 || v.High <= *v.WinRate || v.Low >= *v.WinRate {
		t.Fatal(v)
	}
	for _, v := range rows {
		if v.Name == "Breakdown" && (v.PF == nil || *v.PF != 0) {
			t.Fatal("all losses", v)
		}
		if v.ID == 0 && (v.PF != nil || v.EV != 1) {
			t.Fatal("all wins", v)
		}
	}
	all, _ = get("tag_id=1&with_tag=2")
	if all.Count != 2 || all.Net != -5 {
		t.Fatal(all)
	}
	all, _ = get("untagged=1")
	if all.Count != 1 || math.Abs(all.EV-1) > 1e-8 {
		t.Fatal(all)
	}
	all, rows = get("end=2025-06-01")
	if all.Count != 0 || len(rows) != 0 || all.WinRate != nil || all.PF != nil {
		t.Fatal(all)
	}
}

func TestTagJournalPreviewAndStatement(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(t.TempDir()+"/example.db", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := New(config.Defaults(), db).Handler()
	const symbol = "ZZZX"
	const opening = "1234567890abcdef1234567890abcdef"
	at := time.Date(2025, 1, 17, 14, 31, 0, 0, time.UTC)
	d := journalwire.Day{Format: journalwire.Format, Date: "2025-01-17", Mode: "live",
		Fills: []journalwire.Fill{
			{Key: opening, At: at.UnixMicro(), Symbol: symbol, Quantity: 10, Price: 10000000},
			{Key: "aaaabbbbccccdddd1234567890123456", At: at.Add(time.Minute).UnixMicro(), Symbol: symbol, Quantity: -10, Price: 11000000},
		},
		Reviews: map[string]journalwire.Review{opening: {Revision: 1, Reviewed: true, Tags: []journalwire.Tag{{Name: "Fashionably Late", Color: "#335577"}}}},
	}
	zip, err := journalwire.Encode(d)
	if err != nil {
		t.Fatal(err)
	}
	def, err := db.CreateTag(ctx, "Fashionably Late", "#556677")
	if err != nil {
		t.Fatal(err)
	}
	catalog := httptest.NewRecorder()
	h.ServeHTTP(catalog, httptest.NewRequest(http.MethodGet, "/api/v1/tags?catalog=1", nil))
	var list []storage.Tag
	if err = json.Unmarshal(catalog.Body.Bytes(), &list); err != nil || len(list) != 1 || list[0].ID != def.ID {
		t.Fatal("unused active tag missing from catalog")
	}
	type preview struct {
		Token string
		Check storage.ImportCheck
	}
	upload := func(name string, data []byte) preview {
		t.Helper()
		var buf bytes.Buffer
		form := multipart.NewWriter(&buf)
		part, err := form.CreateFormFile("file", name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write(data); err != nil {
			t.Fatal(err)
		}
		if err = form.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/imports/preview", &buf)
		req.Header.Set("Content-Type", form.FormDataContentType())
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		var p preview
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil || p.Token == "" {
			t.Fatal(w.Code, w.Body.String())
		}
		return p
	}
	commit := func(p preview, confirmed bool, want int) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"token": p.Token, "filename": "session", "confirm_overlap": confirmed})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/imports/commit", bytes.NewReader(b)))
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	p := upload("export.zip", zip)
	if p.Check.Tagged != 1 || p.Check.Closed != 1 || p.Check.Gross != 10000000 || p.Check.Matched != 0 {
		t.Fatal(p)
	}
	ts, err := db.Trades(ctx, time.Time{}, time.Time{})
	if err != nil || len(ts) != 0 {
		t.Fatal("preview inserted trades")
	}
	commit(p, false, 200)
	st := upload("trades.csv", []byte("Account Statement for TEST\nDATE,TIME,TYPE,REF #,DESCRIPTION,Misc Fees,Commissions & Fees,AMOUNT,BALANCE\n1/17/25,09:31:00,TRD,1,BOT +10 ZZZX @10.00,0,0,0,0\n1/17/25,09:32:00,TRD,2,SOLD -10 ZZZX @11.00,-0.03,0,0,0\n"))
	if st.Check.Reconciled != 2 {
		t.Fatal(st)
	}
	commit(st, false, 409)
	ts, err = db.Trades(ctx, time.Time{}, time.Time{})
	if err != nil || len(ts) != 1 || ts[0].YTT.Statement {
		t.Fatal("unconfirmed match changed the ledger")
	}
	commit(st, true, 200)
	again := upload("export.zip", zip)
	if !again.Check.Duplicate {
		t.Fatal("duplicate undetected")
	}
	commit(again, false, 200)
	ts, err = db.Trades(ctx, time.Time{}, time.Time{})
	if err != nil || len(ts) != 1 || ts[0].Net != 9970000 || !ts[0].YTT.Statement || len(ts[0].Tags) != 1 || ts[0].Tags[0].Color != "#556677" || ts[0].Tags[0].ID != def.ID {
		t.Fatal("unreconciled import or lost tag", err)
	}
}
