package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"tale-of-the-tape/internal/config"
	"tale-of-the-tape/internal/storage"
)

func TestBookURLFormats(t *testing.T) {
	for _, link := range []string{
		"http://localhost:8081/api/open-chart/aapl/2026-02-18/0945",
		"http://localhost:8081/api/open-chart/AAPL/2026-02-18/09:45",
		"http://localhost:8081/api/open-chart?ticker=AAPL&date=2026-02-18&time=0945",
		"http://localhost:8081/api/open-chart?ticker=AAPL&date=2026-02-18&time=09%3A45",
		"http://localhost:8081/chart?ticker=AAPL&date=2026-02-18&time=0945",
	} {
		t.Run(link, func(t *testing.T) {
			e, err := normalizeBookEntry(bookInput{URL: link, Tag: " opening drive "}, "http://unused:8081")
			if err != nil {
				t.Fatal(err)
			}
			if e.Ticker != "AAPL" || e.Date != "2026-02-18" || e.Time != "09:45" || e.Tag != "opening drive" {
				t.Fatalf("entry: %+v", e)
			}
			u, _ := url.Parse(e.URL)
			if u.Host != "localhost:8081" || u.Path != "/api/open-chart" || u.Query().Get("signal") != "buy" || u.Query().Get("resolution") != "1m" {
				t.Fatalf("URL: %s", e.URL)
			}
		})
	}
	e, err := normalizeBookEntry(bookInput{URL: "https://charts.example/polygon/chart?ticker=BRK.B&date=2026-02-18&time=1559&resolution=5m&signal=sell", Tag: "close"}, "")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(e.URL)
	if u.Path != "/polygon/api/open-chart" || u.Query().Get("resolution") != "5m" || u.Query().Get("signal") != "sell" || e.Time != "15:59" {
		t.Fatalf("entry: %+v", e)
	}
	for _, link := range []string{"http://localhost:8081/api/open-chart/AAPL/2026-02-18", "http://localhost:8081/chart?ticker=AAPL&date=2026-02-18"} {
		e, err = normalizeBookEntry(bookInput{URL: link, Tag: "day"}, "")
		if err != nil || e.Time != "" || strings.Contains(e.URL, "time=") {
			t.Fatalf("full day: %+v %v", e, err)
		}
	}
	e, err = normalizeBookEntry(bookInput{Ticker: " nvda ", Date: "2026-02-18", Time: "09:45", Tag: "setup"}, "https://charts.example/polygon/")
	if err != nil || e.Ticker != "NVDA" || !strings.HasPrefix(e.URL, "https://charts.example/polygon/api/open-chart?") {
		t.Fatalf("manual: %+v %v", e, err)
	}
}

func TestBookRejectsInvalidInput(t *testing.T) {
	valid := "http://localhost:8081/chart?ticker=AAPL&date=2026-02-18&time=0945"
	for _, link := range []string{
		"javascript:alert(1)", "file:///chart?ticker=AAPL", "https://user:secret@example.com/chart?ticker=AAPL&date=2026-02-18", "https://example.com/",
		strings.Replace(valid, "2026-02-18", "2026-02-30", 1), strings.Replace(valid, "0945", "2460", 1), strings.Replace(valid, "0945", "9:45", 1),
		strings.Replace(valid, "AAPL", "%3Cscript%3E", 1), valid + "&time=1000", valid + "&signal=hold", valid + "&resolution=7m", valid + "&ticker=%zz",
		"http://localhost:8081/api/open-chart/AAPL/2026-02-18/0945/extra", "http://localhost:8081/api/open-chart/AAPL/2026-02-18/0945?ticker=NVDA",
	} {
		t.Run(link, func(t *testing.T) {
			if _, err := normalizeBookEntry(bookInput{URL: link, Tag: "setup"}, ""); err == nil {
				t.Fatalf("accepted invalid URL: %s", link)
			}
		})
	}
	for _, in := range []bookInput{
		{URL: valid, Tag: " "}, {URL: valid, Tag: strings.Repeat("a", 101)},
		{Ticker: "AAPL", Date: "2026-02-18", Tag: "setup"},
		{Ticker: "AAPL", Date: "2026-2-18", Time: "0945", Tag: "setup"},
	} {
		if _, err := normalizeBookEntry(in, "http://localhost:8081"); err == nil {
			t.Fatalf("accepted invalid input: %+v", in)
		}
	}
}

func TestBookAPI(t *testing.T) {
	st, err := storage.Open(t.TempDir()+"/book.db", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	h := New(config.Defaults(), st).Handler()
	request := func(method, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/book", strings.NewReader(body)))
		return w
	}
	if w := request("GET", ""); w.Code != 200 || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("empty: %d %s", w.Code, w.Body.String())
	}
	for i, body := range []string{
		`{"url":"http://localhost:8081/api/open-chart/AAPL/2026-02-18/0945","tag":"Opening drive"}`,
		`{"ticker":"aapl","date":"2026-02-18","time":"09:45","tag":"opening drive"}`,
	} {
		w := request("POST", body)
		want := http.StatusCreated
		if i == 1 {
			want = http.StatusOK
		}
		if w.Code != want {
			t.Fatalf("save: %d %s", w.Code, w.Body.String())
		}
	}
	var entries []storage.BookEntry
	w := request("GET", "")
	if err := json.Unmarshal(w.Body.Bytes(), &entries); err != nil || len(entries) != 1 || entries[0].Tag != "Opening drive" {
		t.Fatalf("list: %s %v", w.Body.String(), err)
	}
	for _, body := range []string{`{`, `{}`, `{"tag":"setup","url":"javascript:alert(1)"}`, `{"ticker":"AAPL","date":"2026-02-18","time":"0945","tag":"setup"} {}`} {
		if w := request("POST", body); w.Code != http.StatusBadRequest {
			t.Fatalf("invalid: %d %s", w.Code, w.Body.String())
		}
	}
	if w := request("DELETE", ""); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("method: %d", w.Code)
	}
}
