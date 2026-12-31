// Package journalwire defines the portable, single-session YTT v1 contract.
// Keep this file identical in both repositories. Times are UTC microseconds;
// prices, fees and other money are millionths of a dollar. No raw snapshots.
package journalwire

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const Format = "ytt-journal/v1"
const MaxBytes = 12 << 20

type Tag struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}
type Review struct {
	Revision int64  `json:"revision"`
	Tags     []Tag  `json:"tags,omitempty"`
	Note     string `json:"note,omitempty"`
	Reviewed bool   `json:"reviewed,omitempty"`
}
type Stop struct {
	At       int64  `json:"at_us"`
	Price    int64  `json:"price"`
	Quantity int64  `json:"quantity"`
	State    string `json:"state"`
	Order    string `json:"order,omitempty"`
}

// Gap is a last-known, pre-intent observation from local live DaiDai.
type Gap struct {
	EventMS int64   `json:"event_ms"`
	Price   float64 `json:"price"`
	CAvg    float64 `json:"cavg,omitempty"`
	ADR     float64 `json:"adr20,omitempty"`
	VWAP    float64 `json:"rth_vwap,omitempty"`
	Moves   *Moves  `json:"adr_moves,omitempty"`
}
type Moves struct {
	High float64 `json:"from_high"`
	Low  float64 `json:"from_low"`
}
type Context struct {
	Gap         *Gap    `json:"gap,omitempty"`
	QQQ         *Gap    `json:"qqq,omitempty"`
	Action      string  `json:"action,omitempty"`
	At          int64   `json:"intent_us,omitempty"`
	Limit       int64   `json:"entry_limit,omitempty"`
	Original    int64   `json:"planned_stop,omitempty"`
	PlannedQty  int64   `json:"planned_qty,omitempty"`
	Bid         int64   `json:"bid,omitempty"`
	Ask         int64   `json:"ask,omitempty"`
	Last        int64   `json:"last,omitempty"`
	QuoteAt     int64   `json:"quote_us,omitempty"`
	Setup       string  `json:"setup,omitempty"`
	Rank        int     `json:"rank,omitempty"`
	Quality     int     `json:"quality,omitempty"`
	Provisional bool    `json:"provisional,omitempty"`
	Reference   float64 `json:"reference,omitempty"`
	SignalStop  float64 `json:"signal_stop,omitempty"`
	SignalAt    int64   `json:"signal_ms,omitempty"`
	Stops       []Stop  `json:"stops,omitempty"`
}
type Fill struct {
	Key          string `json:"key"`
	Symbol       string `json:"symbol"`
	At           int64  `json:"at_us"`
	Quantity     int64  `json:"quantity"`
	Price        int64  `json:"price"`
	Fees         int64  `json:"fees"`
	Commission   int64  `json:"commission"`
	CostObserved bool   `json:"cost_observed,omitempty"`
	Intent       string `json:"intent,omitempty"`
	Order        string `json:"order,omitempty"`
}
type Day struct {
	Format string `json:"format"`
	Date   string `json:"date"`
	Scope  string `json:"scope,omitempty"`
	Mode   string `json:"mode,omitempty"`
	Fills  []Fill `json:"fills"`
	// Keyed by the execution that opened (or reversed into) the position.
	Reviews  map[string]Review  `json:"reviews"`
	Contexts map[string]Context `json:"contexts"`
	DayNote  Review             `json:"day_note"`
}

var keyPattern = regexp.MustCompile("^[0-9a-f]{32}$")
var symbolPattern = regexp.MustCompile("^[A-Z][A-Z0-9.-]{0,14}$")
var colorPattern = regexp.MustCompile("^#[0-9a-fA-F]{6}$")

func CleanTag(t Tag) (Tag, error) {
	t.Name = strings.Join(strings.Fields(t.Name), " ")
	if t.Name == "" || utf8.RuneCountInString(t.Name) > 80 || strings.IndexFunc(t.Name, unicode.IsControl) >= 0 {
		return Tag{}, errors.New("tag must be 1–80 printable characters")
	}
	if t.Color == "" {
		t.Color = "#58a6ff"
	}
	if !colorPattern.MatchString(t.Color) {
		return Tag{}, errors.New("invalid tag color")
	}
	return t, nil
}
func (r Review) Validate() error {
	if r.Revision < 0 || len(r.Tags) > 40 || len(r.Note) > 16000 || strings.ContainsRune(r.Note, 0) {
		return errors.New("invalid review (maximum 40 tags and 16 KB of notes)")
	}
	names := map[string]bool{}
	for _, t := range r.Tags {
		c, e := CleanTag(t)
		if e != nil {
			return e
		}
		k := strings.ToLower(c.Name)
		if c != t || names[k] {
			return errors.New("invalid or repeated tag")
		}
		names[k] = true
	}
	return nil
}

// Openings returns both open and closed position keys. An execution reversing
// from long to short belongs to two trades but opens only the second one.
func (d Day) Openings() map[string]bool {
	pos := map[string]int64{}
	active := map[string]string{}
	closed := map[string]bool{}
	for _, f := range d.Fills {
		q := pos[f.Symbol]
		n := q + f.Quantity
		if q != 0 && (n == 0 || (q > 0) != (n > 0)) {
			closed[active[f.Symbol]] = true
		}
		if n != 0 && (q == 0 || (q > 0) != (n > 0)) {
			active[f.Symbol] = f.Key
			closed[f.Key] = false
		}
		pos[f.Symbol] = n
	}
	return closed
}
func (d Day) Validate() error {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return err
	}
	if _, err = time.Parse("2006-01-02", d.Date); err != nil || d.Format != Format || len(d.Fills) > 30000 || (d.Scope != "" && !keyPattern.MatchString(d.Scope)) || len(d.Mode) > 24 {
		return errors.New("invalid journal format, date or source")
	}
	if err = d.DayNote.Validate(); err != nil {
		return err
	}
	if len(d.DayNote.Tags) > 0 {
		return errors.New("day tags are not supported")
	}
	seen := map[string]bool{}
	openInts := map[string]bool{}
	var prev, notional int64
	for _, f := range d.Fills {
		if !keyPattern.MatchString(f.Key) || seen[f.Key] || !symbolPattern.MatchString(f.Symbol) || f.At < prev || time.UnixMicro(f.At).In(loc).Format("2006-01-02") != d.Date ||
			f.Quantity == 0 || f.Quantity > 10000000 || f.Quantity < -10000000 || f.Price <= 0 || f.Price > 1000000000000 || f.Fees < 0 || f.Fees > 1000000000 || f.Commission < 0 || f.Commission > 1000000000 ||
			(f.Intent != "" && !keyPattern.MatchString(f.Intent)) || (f.Order != "" && !keyPattern.MatchString(f.Order)) {
			return errors.New("invalid, duplicate, out-of-order or wrong-day fill")
		}
		q := f.Quantity
		if q < 0 {
			q = -q
		}
		if f.Price > (2_000_000_000_000_000_000-notional)/q {
			return errors.New("journal value too large")
		}
		notional += q * f.Price
		prev = f.At
		seen[f.Key] = true
		if f.Intent != "" {
			openInts[f.Intent] = true
		}
	}
	opens := d.Openings()
	for k, v := range d.Reviews {
		if _, ok := opens[k]; !ok {
			return errors.New("review has no matching opening fill")
		}
		if err = v.Validate(); err != nil {
			return err
		}
	}
	for k, x := range d.Contexts {
		if !openInts[k] || len(x.Action) > 60 || len(x.Setup) > 256 || len(x.Stops) > 500 || x.Original < 0 || x.Original > 1e12 || x.Limit < 0 || x.Limit > 1e12 || x.PlannedQty < 0 || x.PlannedQty > 10000000 {
			return errors.New("invalid entry context")
		}
		for _, st := range x.Stops {
			if st.Quantity < 0 || st.Quantity > 1e7 || st.Price < 0 || st.Price > 1e12 || len(st.State) > 60 || (st.Order != "" && !keyPattern.MatchString(st.Order)) {
				return errors.New("invalid stop observation")
			}
		}
	}
	return nil
}
func Encode(d Day) ([]byte, error) {
	if err := d.Validate(); err != nil {
		return nil, err
	}
	b, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	if len(b) > MaxBytes {
		return nil, errors.New("journal too large")
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, err := z.Create("journal.json")
	if err != nil {
		return nil, err
	}
	if _, err = w.Write(b); err != nil {
		return nil, err
	}
	if err = z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Decode recognizes our reserved ZIP member without extracting any files.
func Decode(z *zip.Reader) (Day, bool, error) {
	var d Day
	for _, f := range z.File {
		if f.Name != "journal.json" {
			continue
		}
		if len(z.File) != 1 || f.UncompressedSize64 > MaxBytes {
			return d, true, errors.New("expected one bounded journal.json file")
		}
		r, e := f.Open()
		if e != nil {
			return d, true, e
		}
		defer r.Close()
		b, e := io.ReadAll(io.LimitReader(r, MaxBytes+1))
		if e != nil || len(b) > MaxBytes {
			return d, true, errors.New("corrupt or oversized journal")
		}
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields()
		if e = dec.Decode(&d); e != nil {
			return d, true, fmt.Errorf("invalid journal: %w", e)
		}
		if dec.Decode(new(any)) != io.EOF {
			return d, true, errors.New("trailing journal data")
		}
		return d, true, d.Validate()
	}
	return d, false, nil
}
