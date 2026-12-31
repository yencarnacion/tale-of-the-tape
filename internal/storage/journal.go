package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"tale-of-the-tape/internal/journalwire"
	"tale-of-the-tape/internal/positions"
	"tale-of-the-tape/internal/risk"
)

const journalSchema = `
CREATE INDEX IF NOT EXISTS execution_symbol_time ON executions(symbol,executed_at);
CREATE TABLE IF NOT EXISTS ytt_fills(
 execution_id INTEGER PRIMARY KEY REFERENCES executions(id),source_key TEXT UNIQUE NOT NULL,
 scope TEXT NOT NULL, statement INTEGER NOT NULL, evidence TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS ytt_trades(
 round_trip_id INTEGER PRIMARY KEY REFERENCES round_trips(id),opening TEXT UNIQUE NOT NULL REFERENCES ytt_fills(source_key),
 revision INTEGER NOT NULL, review TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS ytt_day_notes(day TEXT NOT NULL,revision INTEGER NOT NULL,note TEXT NOT NULL,PRIMARY KEY(day,revision));
CREATE TABLE IF NOT EXISTS ytt_review_history(opening TEXT NOT NULL,revision INTEGER NOT NULL,review TEXT NOT NULL,PRIMARY KEY(opening,revision));
`

type JournalInfo struct {
	Review    journalwire.Review  `json:"review"`
	Entry     journalwire.Context `json:"entry"`
	Statement bool                `json:"statement"`
	Mode      string              `json:"mode"`
}
type Evidence struct {
	Fill    journalwire.Fill    `json:"fill"`
	Context journalwire.Context `json:"context"`
	Mode    string              `json:"mode"`
}
type ImportCheck struct {
	Source     string `json:"source"`
	Mode       string `json:"mode,omitempty"`
	Date       string `json:"date,omitempty"`
	Closed     int    `json:"closed"`
	Open       int    `json:"open"`
	Tagged     int    `json:"tagged"`
	Notes      int    `json:"notes"`
	Planned    int    `json:"planned"`
	Gross      int64  `json:"gross"`
	Matched    int    `json:"matched"`
	Reconciled int    `json:"reconciled"`
	Duplicate  bool   `json:"duplicate"`
}
type match struct {
	id         int64
	statement  bool
	old        positions.Execution
	key, scope string
	evidence   []byte
}
type session struct{ symbol, day string }
type plan struct {
	ImportCheck
	matches map[int]match
	skip    map[int]bool
}

// Once a source or account is known, only identical metadata may match.
// A later snapshot may fill missing information for the same immutable fill.
func sameOrRicherScope(old, next string) bool {
	if old == next {
		return true
	}
	a, b := strings.Split(old, ":"), strings.Split(next, ":")
	return len(a) == 3 && len(b) == 3 && a[0] == "ytt" && b[0] == "ytt" &&
		(a[1] == "" || a[1] == b[1]) && (a[2] == "" || a[2] == b[2])
}

func (s *Store) CheckImport(ctx context.Context, sha string, xs []positions.Execution, d *journalwire.Day) (ImportCheck, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ImportCheck{}, err
	}
	defer tx.Rollback()
	p, err := prepare(ctx, tx, sha, xs, d)
	return p.ImportCheck, err
}

// Only link complete, ordered symbol/day streams. A YTT refresh may
// extend its own exact prefix. Never infer a match from P&L or the ticker.
func prepare(ctx context.Context, tx *sql.Tx, sha string, xs []positions.Execution, d *journalwire.Day) (plan, error) {
	p := plan{matches: map[int]match{}, skip: map[int]bool{}}
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM import_batches WHERE sha256=?)", sha).Scan(&p.Duplicate); err != nil {
		return p, err
	}
	if d != nil {
		if err := d.Validate(); err != nil {
			return p, err
		}
		if len(xs) != len(d.Fills) {
			return p, errors.New("journal execution count mismatch")
		}
		p.Source = "YTT"
		p.Mode = d.Mode
		p.Date = d.Date
		for k, closed := range d.Openings() {
			if closed {
				p.Closed++
			} else {
				p.Open++
			}
			if len(d.Reviews[k].Tags) > 0 {
				p.Tagged++
			}
			if d.Reviews[k].Note != "" {
				p.Notes++
			}
		}
		for _, r := range positions.Build(xs) {
			p.Gross += r.Gross
			f := d.Fills[r.Executions[0].Row-1]
			if d.Contexts[f.Intent].Original > 0 {
				p.Planned++
			}
		}
	} else {
		p.Source = "Thinkorswim"
		var has bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM ytt_fills)").Scan(&has); err != nil || !has {
			return p, err
		}
	}
	if p.Duplicate {
		return p, nil
	}
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return p, err
	}
	groups := map[session][]int{}
	seen := map[string]int{}
	for i, x := range xs {
		if d == nil {
			key := fingerprint(x)
			if j, ok := seen[key]; ok {
				if xs[j].Fees != x.Fees || xs[j].Commission != x.Commission {
					return p, errors.New("overlapping statements disagree on fees")
				}
				p.skip[i] = true
				continue
			}
			seen[key] = i
		}
		k := session{x.Symbol, x.At.In(loc).Format("2006-01-02")}
		groups[k] = append(groups[k], i)
	}
	// One export cannot be attributed to different brokerage accounts
	// just because different symbols happen to match on the same day.
	linked := map[string]string{}
	for k, index := range groups {
		start, _ := time.ParseInLocation("2006-01-02", k.day, loc)
		rows, e := tx.QueryContext(ctx, `SELECT e.id,e.account,e.action,e.quantity,e.price,e.executed_at,e.commission,e.fees,
  COALESCE(y.source_key,''),COALESCE(y.scope,''),COALESCE(y.statement,1),y.evidence
  FROM executions e LEFT JOIN ytt_fills y ON y.execution_id=e.id WHERE e.symbol=? AND e.executed_at>=? AND e.executed_at<? ORDER BY e.executed_at,e.source_row,e.id`, k.symbol, start.UnixMicro(), start.AddDate(0, 0, 1).UnixMicro())
		if e != nil {
			return p, e
		}
		var old []match
		hasYTT := false
		hasStatement := false
		for rows.Next() {
			var m match
			var at int64
			if e = rows.Scan(&m.id, &m.old.Account, &m.old.Action, &m.old.Quantity, &m.old.Price, &at, &m.old.Commission, &m.old.Fees, &m.key, &m.scope, &m.statement, &m.evidence); e != nil {
				rows.Close()
				return p, e
			}
			m.old.At = time.UnixMicro(at)
			old = append(old, m)
			hasYTT = hasYTT || m.key != ""
			hasStatement = hasStatement || m.statement
		}
		if e = rows.Err(); e != nil {
			return p, e
		}
		if len(old) == 0 || d == nil && !hasYTT {
			continue
		}
		conflict := fmt.Errorf("%s %s: overlapping executions do not match exactly. Check accounts, order, quantities, timestamps and prices before importing; no records changed", k.symbol, k.day)
		if len(index) != len(old) && !(d != nil && hasYTT && !hasStatement && len(index) > len(old)) {
			return p, conflict
		}
		sort.SliceStable(index, func(a, b int) bool {
			l, r := xs[index[a]], xs[index[b]]
			if l.At.Equal(r.At) {
				return l.Row < r.Row
			}
			return l.At.Before(r.At)
		})
		for j, m := range old {
			i := index[j]
			x := xs[i]
			if x.Action != m.old.Action || x.Price != m.old.Price || x.Quantity != m.old.Quantity || x.At.Unix() != m.old.At.Unix() || x.Account != xs[index[0]].Account || m.old.Account != old[0].old.Account {
				return p, conflict
			}
			if d != nil {
				if m.key != "" && (m.key != d.Fills[i].Key || !sameOrRicherScope(m.scope, x.Account)) {
					return p, conflict
				}
				if !m.statement && !x.At.Equal(m.old.At) {
					return p, conflict
				}
				if m.statement && d.Mode != "" && d.Mode != "live" {
					return p, conflict
				}
				if m.statement {
					if account, ok := linked[x.Account]; ok && account != m.old.Account {
						return p, conflict
					}
					linked[x.Account] = m.old.Account
					if m.key == "" {
						p.Reconciled++
					}
				}
			} else {
				if m.key == "" || (!strings.HasPrefix(m.scope, "ytt:live:") && !strings.HasPrefix(m.scope, "ytt::")) {
					return p, conflict
				}
				if m.statement && (x.Account != m.old.Account || x.Commission != m.old.Commission || x.Fees != m.old.Fees) {
					return p, conflict
				}
				if account, ok := linked[m.scope]; ok && account != x.Account {
					return p, conflict
				}
				linked[m.scope] = x.Account
				if !m.statement {
					p.Reconciled++
				}
			}
			p.matches[i] = m
			p.Matched++
		}
	}
	for scope, account := range linked {
		if strings.HasSuffix(scope, ":") {
			continue
		} // A legacy journal may have no account hint.
		var conflict bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ytt_fills y JOIN executions e ON e.id=y.execution_id
        WHERE y.scope=? AND y.statement=1 AND e.account<>?)`, scope, account).Scan(&conflict); err != nil {
			return p, err
		}
		if conflict {
			return p, errors.New("journal is already linked to a different statement account")
		}
	}
	return p, nil
}

// Retain previous observations when a snapshot came from an older backup.
// Never let a stale ZIP remove a stop, a known fee or an intent link.
func mergeEvidence(raw []byte, next Evidence) (Evidence, error) {
	if len(raw) == 0 {
		return next, nil
	}
	var prev Evidence
	if err := json.Unmarshal(raw, &prev); err != nil {
		return next, err
	}
	a, b := prev.Fill, &next.Fill
	if a.Key != b.Key || a.At != b.At || (a.Intent != "" && b.Intent != "" && a.Intent != b.Intent) || (a.Order != "" && b.Order != "" && a.Order != b.Order) {
		return next, errors.New("conflicting YTT execution identity")
	}
	if b.Intent == "" {
		b.Intent = a.Intent
	}
	if b.Order == "" {
		b.Order = a.Order
	}
	if a.CostObserved {
		if b.CostObserved && (b.Fees != a.Fees || b.Commission != a.Commission) {
			return next, errors.New("YTT snapshots disagree on observed fees. Check the broker statement")
		}
		b.Fees, b.Commission, b.CostObserved = a.Fees, a.Commission, true
	}
	old, c := prev.Context, &next.Context
	if c.Action == "" {
		*c = old
		return next, nil
	}
	if old.Action != "" && old.Action != c.Action || old.Original != 0 && c.Original != 0 && old.Original != c.Original {
		return next, errors.New("conflicting YTT entry plans")
	}
	if c.Gap == nil {
		c.Gap = old.Gap
	}
	if c.QQQ == nil {
		c.QQQ = old.QQQ
	}
	if c.Original == 0 {
		c.Original = old.Original
	}
	if c.PlannedQty == 0 {
		c.PlannedQty = old.PlannedQty
	}
	if c.Limit == 0 {
		c.Limit = old.Limit
	}
	if c.QuoteAt == 0 && old.QuoteAt != 0 {
		c.QuoteAt, c.Bid, c.Ask, c.Last = old.QuoteAt, old.Bid, old.Ask, old.Last
	}
	if c.Setup == "" && old.Setup != "" {
		c.Setup, c.Rank, c.Quality, c.Provisional = old.Setup, old.Rank, old.Quality, old.Provisional
		c.Reference, c.SignalStop, c.SignalAt = old.Reference, old.SignalStop, old.SignalAt
	}
	for i := 0; i < len(old.Stops) && i < len(c.Stops); i++ {
		if old.Stops[i] != c.Stops[i] {
			return next, errors.New("conflicting YTT stop history")
		}
	}
	if len(c.Stops) < len(old.Stops) {
		c.Stops = old.Stops
	}
	return next, nil
}

// Import prices stay in micros. Keep the already-imported order and
// higher precision time when applying statement costs to an existing trade.
func (p plan) save(ctx context.Context, tx *sql.Tx, batch int64, xs []positions.Execution, d *journalwire.Day) (int, bool, error) {
	added := 0
	changed := false
	for i, x := range xs {
		if p.skip[i] {
			continue
		}
		m, exists := p.matches[i]
		id := m.id
		if !exists {
			res, e := tx.ExecContext(ctx, "INSERT INTO executions(batch_id,account,symbol,action,quantity,price,commission,fees,executed_at,source_row,fingerprint) VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(fingerprint) DO NOTHING", batch, x.Account, x.Symbol, x.Action, x.Quantity, x.Price, x.Commission, x.Fees, x.At.UnixMicro(), x.Row, fingerprint(x))
			if e != nil {
				return 0, false, e
			}
			n, _ := res.RowsAffected()
			if n == 0 {
				if d != nil {
					return 0, false, errors.New("conflicting journal fingerprint")
				}
				continue
			}
			id, e = res.LastInsertId()
			if e != nil {
				return 0, false, e
			}
			added++
			changed = true
		} else if !m.statement && d == nil {
			if _, e := tx.ExecContext(ctx, `UPDATE executions SET account=?,commission=?,fees=?,fingerprint=? WHERE id=?`, x.Account, x.Commission, x.Fees, fingerprint(x), id); e != nil {
				return 0, false, e
			}
			if _, e := tx.ExecContext(ctx, "UPDATE ytt_fills SET statement=1 WHERE execution_id=?", id); e != nil {
				return 0, false, e
			}
			changed = true
		}
		if d == nil {
			continue
		}
		f := d.Fills[i]
		ev, e := mergeEvidence(m.evidence, Evidence{f, d.Contexts[f.Intent], d.Mode})
		if e != nil {
			return 0, false, e
		}
		if exists && !m.statement {
			fees, commission := m.old.Fees, m.old.Commission
			if ev.Fill.CostObserved {
				fees, commission = ev.Fill.Fees, ev.Fill.Commission
			}
			if fees != m.old.Fees || commission != m.old.Commission || x.Account != m.old.Account {
				if _, e = tx.ExecContext(ctx, `UPDATE executions SET account=?,commission=?,fees=?,fingerprint=? WHERE id=?`, x.Account, commission, fees, fingerprint(x), id); e != nil {
					return 0, false, e
				}
				changed = true
			}
		}
		raw, e := json.Marshal(ev)
		if e != nil {
			return 0, false, e
		}
		if _, e = tx.ExecContext(ctx, `INSERT INTO ytt_fills(execution_id,source_key,scope,statement,evidence) VALUES(?,?,?,?,?)
    ON CONFLICT(execution_id) DO UPDATE SET scope=excluded.scope,evidence=excluded.evidence`, id, f.Key, x.Account, m.statement, string(raw)); e != nil {
			return 0, false, e
		}
	}
	return added, changed, nil
}

// Keep YTT annotations in their own revision stream. Local notes are never
// overwritten. Native tags are additive so reimport cannot erase work.
func attachJournal(ctx context.Context, tx *sql.Tx, d *journalwire.Day) error {
	if d.DayNote.Revision > 0 {
		var previous string
		err := tx.QueryRowContext(ctx, "SELECT note FROM ytt_day_notes WHERE day=? AND revision=?", d.Date, d.DayNote.Revision).Scan(&previous)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if err == nil && previous != d.DayNote.Note {
			return errors.New("conflicting YTT day notes for the same revision")
		}
		if _, e := tx.ExecContext(ctx, "INSERT OR IGNORE INTO ytt_day_notes VALUES(?,?,?)", d.Date, d.DayNote.Revision, d.DayNote.Note); e != nil {
			return e
		}
	}
	names := map[string]int64{}
	rows, e := tx.QueryContext(ctx, "SELECT id,name FROM tags ORDER BY archived,id")
	if e != nil {
		return e
	}
	for rows.Next() {
		var id int64
		var name string
		if e = rows.Scan(&id, &name); e != nil {
			rows.Close()
			return e
		}
		k := tagKey(name)
		if names[k] != 0 {
			names[k] = -1
		} else {
			names[k] = id
		}
	}
	if e = rows.Err(); e != nil {
		return e
	}
	for opening, closed := range d.Openings() {
		v := d.Reviews[opening]
		b, e := json.Marshal(v)
		if e != nil {
			return e
		}
		if v.Revision > 0 {
			var prior string
			e = tx.QueryRowContext(ctx, "SELECT review FROM ytt_review_history WHERE opening=? AND revision=?", opening, v.Revision).Scan(&prior)
			if e != nil && e != sql.ErrNoRows {
				return e
			}
			if e == nil && prior != string(b) {
				return errors.New("conflicting YTT edits for the same trade revision")
			}
			if _, e = tx.ExecContext(ctx, "INSERT OR IGNORE INTO ytt_review_history VALUES(?,?,?)", opening, v.Revision, string(b)); e != nil {
				return e
			}
		}
		if !closed {
			continue
		}
		// An opening can have a saved review before it becomes a round trip.
		// Recover its latest revision even when closed by an older copy.
		var prior string
		e = tx.QueryRowContext(ctx, "SELECT review FROM ytt_review_history WHERE opening=? AND revision>? ORDER BY revision DESC LIMIT 1", opening, v.Revision).Scan(&prior)
		if e != nil && e != sql.ErrNoRows {
			return e
		}
		if e == nil {
			if e = json.Unmarshal([]byte(prior), &v); e != nil {
				return e
			}
			b = []byte(prior)
		}
		// For a reversal the same source execution closes one side and opens
		// the other. Only the new direction owns the annotation.
		var id int64
		e = tx.QueryRowContext(ctx, `SELECT r.id FROM ytt_fills y JOIN executions e ON y.execution_id=e.id
   JOIN round_trip_executions x ON x.execution_id=e.id JOIN round_trips r ON r.id=x.round_trip_id
   WHERE y.source_key=? AND e.executed_at=r.entry_at AND
    ((e.action='buy' AND r.direction='long') OR (e.action='sell' AND r.direction='short'))`, opening).Scan(&id)
		if e != nil {
			return fmt.Errorf("cannot link opening execution: %w", e)
		}
		res, e := tx.ExecContext(ctx, `INSERT INTO ytt_trades VALUES(?,?,?,?)
   ON CONFLICT(round_trip_id) DO UPDATE SET revision=excluded.revision,review=excluded.review
   WHERE ytt_trades.opening=excluded.opening AND excluded.revision>ytt_trades.revision`, id, opening, v.Revision, string(b))
		if e != nil {
			return e
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue
		}
		for _, t := range v.Tags {
			k := tagKey(t.Name)
			tid := names[k]
			if tid < 0 {
				return fmt.Errorf("ambiguous Tale tag %q; resolve duplicate names before importing", t.Name)
			}
			if tid == 0 {
				r, e := tx.ExecContext(ctx, "INSERT INTO tags(name,color) VALUES(?,?)", t.Name, t.Color)
				if e != nil {
					return e
				}
				tid, e = r.LastInsertId()
				if e != nil {
					return e
				}
				names[k] = tid
			}
			if _, e = tx.ExecContext(ctx, "INSERT OR IGNORE INTO round_trip_tags VALUES(?,?)", id, tid); e != nil {
				return e
			}
		}
	}
	return nil
}
func tagKey(name string) string { return strings.ToLower(strings.Join(strings.Fields(name), " ")) }
func (s *Store) JournalDayNote(ctx context.Context, day string) (string, error) {
	var note string
	err := s.DB.QueryRowContext(ctx, "SELECT note FROM ytt_day_notes WHERE day=? ORDER BY revision DESC LIMIT 1", day).Scan(&note)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return note, err
}
func journalInfo(evidence, review []byte, statement bool) (*JournalInfo, error) {
	if len(evidence) == 0 {
		return nil, nil
	}
	var ev Evidence
	if e := json.Unmarshal(evidence, &ev); e != nil {
		return nil, e
	}
	j := JournalInfo{Entry: ev.Context, Statement: statement, Mode: ev.Mode}
	if e := json.Unmarshal(review, &j.Review); e != nil {
		return nil, e
	}
	return &j, nil
}

// Only the original broker-confirmed ACTIVE observation may recover risk.
// A planned price alone, later replacement, or pending ACK is insufficient.
func journalRisk(xs []positions.Execution, c journalwire.Context) (risk.Initial, bool) {
	if len(xs) == 0 || c.Original <= 0 {
		return risk.Initial{}, false
	}
	first := xs[0]
	side := "sell"
	prefix := "LONG_"
	if first.Action == "sell" {
		side = "buy"
		prefix = "SHORT_"
	}
	if !strings.HasPrefix(c.Action, prefix) {
		return risk.Initial{}, false
	}
	var original string
	for _, st := range c.Stops {
		if st.Price != c.Original || st.State == "REJECTED" || st.State == "CANCELLED" || st.State == "COMPLETE" {
			break
		}
		if st.Order == "" {
			continue
		}
		if original != "" && original != st.Order {
			break
		}
		original = st.Order
		if st.State != "ACTIVE" {
			continue
		}
		o := risk.Order{Account: first.Account, Symbol: first.Symbol, Side: side, PlacedAt: st.At, StopPrice: st.Price, Quantity: st.Quantity, PositionEffect: "TO CLOSE", Status: "WORKING"}
		r := risk.Derive(xs, []risk.Order{o})
		if r.Status != "reconstructed" {
			break
		}
		r.OrderIDs = nil
		r.Method = "ytt_first_working_stop_v1"
		r.Reason = "Opening fills to original stop first observed working by YTT. Observation time may lag placement."
		return r, true
	}
	return risk.Initial{}, false
}
