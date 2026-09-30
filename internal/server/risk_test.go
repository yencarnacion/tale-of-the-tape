package server

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"tale-of-the-tape/internal/analytics"
	"tale-of-the-tape/internal/config"
	"tale-of-the-tape/internal/positions"
	"tale-of-the-tape/internal/risk"
	"tale-of-the-tape/internal/storage"
	"testing"
	"time"
)

func TestHTTPImportPreservesAndExposesRisk(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "t.db"), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := New(config.Defaults(), st)
	h := s.Handler()
	csv := "Account Statement for TEST\nDATE,TIME,TYPE,REF #,DESCRIPTION,Misc Fees,Commissions & Fees,AMOUNT,BALANCE\n9/4/26,09:44:02,TRD,1,BOT +100 ADSK @9.00,0,0,0,0\n9/4/26,09:50:00,TRD,2,SOLD -100 ADSK @11.00,0,0,0,0\nAccount Order History\nNotes,,Time Placed,Spread,Side,Qty,Pos Effect,Symbol,Exp,Strike,Type,PRICE,,TIF,Status\n,,9/4/26 09:44:01,STOCK,BUY,+100,TO OPEN,ADSK,,,STOCK,10.00,LMT,EXT,FILLED\n,,9/4/26 09:44:04,STOCK,SELL,-100,TO CLOSE,ADSK,,,STOCK,~,MKT,DAY,CANCELED\n,,,,,,,,,,,5.00,STP,STD,\nAccount Trade History\n"
	var body bytes.Buffer
	m := multipart.NewWriter(&body)
	f, err := m.CreateFormFile("file", "statement.csv")
	if err != nil {
		t.Fatal(err)
	}
	f.Write([]byte(csv))
	m.Close()
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/imports/preview", &body)
	req.Header.Set("Content-Type", m.FormDataContentType())
	h.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("preview %d %s", w.Code, w.Body.String())
	}
	var preview struct {
		Token  string `json:"token"`
		Orders int    `json:"order_observations"`
	}
	if err = json.Unmarshal(w.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Orders != 2 {
		t.Fatal(w.Body.String())
	}
	for i := 0; i < 2; i++ {
		b, _ := json.Marshal(map[string]string{"token": preview.Token, "filename": "statement.csv"})
		w = httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/imports/commit", bytes.NewReader(b)))
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		if i == 0 {
			if err = st.SetTradeNote(context.Background(), 1, "keep"); err != nil {
				t.Fatal(err)
			}
		}
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/trades/1", nil))
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var result struct {
		Trade  storage.Trade     `json:"trade"`
		Orders []json.RawMessage `json:"orders"`
	}
	if err = json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Trade.InitialRisk == nil || result.Trade.InitialRisk.Dollars == nil || *result.Trade.InitialRisk.Dollars != 400_000_000 || result.Trade.InitialRisk.EntryLimitRisk == nil || *result.Trade.InitialRisk.EntryLimitRisk != 500_000_000 || result.Trade.Note != "keep" || len(result.Orders) != 2 {
		t.Fatal(w.Body.String())
	}
}

func TestSummaryUsesRecoveredRisk(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "t.db"), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	at := time.Date(2026, 9, 1, 14, 0, 0, 0, time.UTC)
	var xs []positions.Execution
	for i := 0; i < 30; i++ {
		price := int64(12_000_000)
		if i%2 == 1 {
			price = 9_000_000
		}
		xs = append(xs, positions.Execution{Account: "a", Symbol: "X", Action: "buy", Quantity: 100, Price: 10_000_000, At: at.Add(time.Duration(i) * time.Minute)}, positions.Execution{Account: "a", Symbol: "X", Action: "sell", Quantity: 100, Price: price, At: at.Add(time.Duration(i)*time.Minute + 30*time.Second)})
	}
	if _, _, err = st.Commit(ctx, "sqn", "sqn.csv", xs, nil); err != nil {
		t.Fatal(err)
	}
	ts, err := st.Trades(ctx, time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range ts {
		r := int64(100_000_000)
		if tr.Net < 0 {
			r = 200_000_000
		}
		b, _ := json.Marshal(risk.Initial{Status: "reconstructed", Dollars: &r})
		if _, err = st.DB.Exec("INSERT INTO trade_initial_risk(round_trip_id,result) VALUES(?,?)", tr.ID, string(b)); err != nil {
			t.Fatal(err)
		}
	}
	h := New(config.Defaults(), st).Handler()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/analytics/summary?start=2026-09-01&end=2026-09-30", nil))
	var summary analytics.Summary
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if err = json.Unmarshal(w.Body.Bytes(), &summary); err != nil {
		t.Fatal(err)
	}
	if summary.SystemQualityNumber == nil || math.Abs(*summary.SystemQualityNumber-.6*math.Sqrt(29)) > 1e-10 || summary.SQNRiskTrades != 30 || summary.SQNMissingRiskTrades != 0 {
		t.Fatal(w.Body.String())
	}
}
