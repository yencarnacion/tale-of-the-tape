package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"tale-of-the-tape/internal/storage"
)

type bookInput struct {
	URL        string `json:"url"`
	Ticker     string `json:"ticker"`
	Date       string `json:"date"`
	Time       string `json:"time"`
	Tag        string `json:"tag"`
	Resolution string `json:"resolution"`
	Signal     string `json:"signal"`
}

var bookTicker = regexp.MustCompile(`^[A-Z0-9][A-Z0-9.:-]{0,31}$`)
var bookTime = regexp.MustCompile(`^([01][0-9]|2[0-3]):?[0-5][0-9]$`)

// normalizeBookEntry follows Polygon Charts' documented deep-link formats.
// Date and time remain chart wall-clock values, with no browser timezone conversion.
func normalizeBookEntry(in bookInput, base string) (storage.BookEntry, error) {
	var out storage.BookEntry
	in.Tag = strings.TrimSpace(in.Tag)
	if in.Tag == "" || len(in.Tag) > 100 {
		return out, fmt.Errorf("Enter a tag of 1–100 characters.")
	}
	if strings.TrimSpace(in.URL) != "" {
		u, err := url.Parse(strings.TrimSpace(in.URL))
		if err != nil || !bookHTTPURL(u) || len(in.URL) > 4096 {
			return out, fmt.Errorf("Enter a valid http:// or https:// Polygon Charts URL without credentials.")
		}
		q, err := url.ParseQuery(u.RawQuery)
		if err != nil {
			return out, fmt.Errorf("The chart URL has an invalid query string.")
		}
		for _, key := range []string{"ticker", "date", "time", "resolution", "signal"} {
			if len(q[key]) > 1 {
				return out, fmt.Errorf("The chart URL repeats %s.", key)
			}
		}
		in.Ticker, in.Date, in.Time = q.Get("ticker"), q.Get("date"), q.Get("time")
		in.Resolution, in.Signal = q.Get("resolution"), q.Get("signal")
		p := strings.TrimSuffix(u.Path, "/")
		var prefix string
		switch {
		case strings.Contains(p, "/api/open-chart/"):
			idx := strings.LastIndex(p, "/api/open-chart/")
			prefix = p[:idx]
			parts := strings.Split(p[idx+len("/api/open-chart/"):], "/")
			if len(parts) != 2 && len(parts) != 3 {
				return out, fmt.Errorf("Use /api/open-chart/TICKER/YYYY-MM-DD with an optional /HHMM.")
			}
			if q.Has("ticker") || q.Has("date") || q.Has("time") {
				return out, fmt.Errorf("Use either path or query parameters for ticker, date, and time, without mixing them.")
			}
			in.Ticker, in.Date = parts[0], parts[1]
			if len(parts) == 3 {
				in.Time = parts[2]
			}
		case strings.HasSuffix(p, "/api/open-chart"):
			prefix = strings.TrimSuffix(p, "/api/open-chart")
		case strings.HasSuffix(p, "/chart"):
			prefix = strings.TrimSuffix(p, "/chart")
		default:
			return out, fmt.Errorf("Use a Polygon Charts /api/open-chart or /chart URL.")
		}
		u.Path, u.RawPath, u.RawQuery, u.Fragment = prefix, "", "", ""
		base = u.String()
	} else if strings.TrimSpace(in.Time) == "" {
		return out, fmt.Errorf("Enter a chart time (HH:MM).")
	}
	in.Ticker = strings.ToUpper(strings.TrimSpace(in.Ticker))
	in.Date, in.Time = strings.TrimSpace(in.Date), strings.TrimSpace(in.Time)
	if !bookTicker.MatchString(in.Ticker) {
		return out, fmt.Errorf("Enter a valid ticker, such as AAPL or BRK.B.")
	}
	if date, err := time.Parse("2006-01-02", in.Date); err != nil || date.Format("2006-01-02") != in.Date {
		return out, fmt.Errorf("Enter a valid date in YYYY-MM-DD format.")
	}
	if in.Time != "" {
		if !bookTime.MatchString(in.Time) {
			return out, fmt.Errorf("Enter a valid time in HHMM or HH:MM format (00:00–23:59).")
		}
		in.Time = strings.ReplaceAll(in.Time, ":", "")
		in.Time = in.Time[:2] + ":" + in.Time[2:]
	}
	if in.Resolution == "" {
		in.Resolution = "1m"
	}
	switch in.Resolution {
	case "1m", "2m", "3m", "5m", "10m", "15m", "30m", "1h":
	default:
		return out, fmt.Errorf("Unsupported chart resolution.")
	}
	if in.Signal == "" {
		in.Signal = "buy"
	}
	if in.Signal != "buy" && in.Signal != "sell" {
		return out, fmt.Errorf("Chart signal must be buy or sell.")
	}
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || !bookHTTPURL(u) {
		return out, fmt.Errorf("Set a valid Polygon Charts URL in Settings first.")
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/api/open-chart"
	u.RawPath, u.Fragment = "", ""
	q := url.Values{"ticker": {in.Ticker}, "date": {in.Date}, "resolution": {in.Resolution}, "signal": {in.Signal}}
	if in.Time != "" {
		q.Set("time", strings.ReplaceAll(in.Time, ":", ""))
	}
	u.RawQuery = q.Encode()
	return storage.BookEntry{Ticker: in.Ticker, Date: in.Date, Time: in.Time, Tag: in.Tag, URL: u.String()}, nil
}

func bookHTTPURL(u *url.URL) bool {
	return u != nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && u.Opaque == ""
}

func (s *Server) book(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		entries, err := s.store.BookEntries(r.Context())
		if err != nil {
			bad(w, "book_read", err.Error(), http.StatusInternalServerError)
			return
		}
		jsonOut(w, entries)
	case http.MethodPost:
		var in bookInput
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&in); err != nil {
			bad(w, "invalid_book_entry", "Enter a valid chart URL and tag, or ticker, date, time, and tag.", http.StatusBadRequest)
			return
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			bad(w, "invalid_book_entry", "Send one chart entry at a time.", http.StatusBadRequest)
			return
		}
		entry, err := normalizeBookEntry(in, s.cfg.Chart.PolygonChartsURL)
		if err != nil {
			bad(w, "invalid_book_entry", err.Error(), http.StatusBadRequest)
			return
		}
		entry, created, err := s.store.AddBookEntry(r.Context(), entry)
		if err != nil {
			bad(w, "book_save", err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if created {
			w.WriteHeader(http.StatusCreated)
		}
		jsonOut(w, map[string]any{"entry": entry, "created": created})
	default:
		w.Header().Set("Allow", "GET, POST")
		bad(w, "method", "Use GET or POST.", http.StatusMethodNotAllowed)
	}
}
