package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"tale-of-the-tape/internal/positions"
	"tale-of-the-tape/internal/risk"
	"time"
)

const riskSchema = `
CREATE TABLE IF NOT EXISTS broker_orders (
 id INTEGER PRIMARY KEY, source_sha TEXT NOT NULL, source_file TEXT NOT NULL,
 source_row INTEGER NOT NULL, account TEXT NOT NULL, symbol TEXT NOT NULL,
 placed_at INTEGER NOT NULL, observation TEXT NOT NULL,
 UNIQUE(source_sha,source_file,source_row)
);
CREATE INDEX IF NOT EXISTS broker_orders_trade_idx ON broker_orders(account,symbol,placed_at);
CREATE TABLE IF NOT EXISTS trade_initial_risk (
 round_trip_id INTEGER PRIMARY KEY REFERENCES round_trips(id) ON DELETE CASCADE,
 result TEXT NOT NULL
);
`

func saveOrdersTx(ctx context.Context, tx *sql.Tx, orders []risk.Order) error {
	for _, o := range orders {
		b, err := json.Marshal(o)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO broker_orders(source_sha,source_file,source_row,account,symbol,placed_at,observation)
   VALUES(?,?,?,?,?,?,?) ON CONFLICT(source_sha,source_file,source_row) DO UPDATE SET observation=excluded.observation,
   account=excluded.account,symbol=excluded.symbol,placed_at=excluded.placed_at`, o.SourceSHA, o.SourceFile, o.SourceRow, o.Account, o.Symbol, o.PlacedAt, string(b)); err != nil {
			return err
		}
	}
	return refreshRiskTx(ctx, tx)
}

// BackfillOrders only adds broker evidence and refreshes derived risk. It does
// not call the position builder or change executions, tags, notes or excursions.
func (s *Store) BackfillOrders(ctx context.Context, orders []risk.Order) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = saveOrdersTx(ctx, tx, orders); err != nil {
		return err
	}
	return tx.Commit()
}
func refreshRiskTx(ctx context.Context, tx *sql.Tx) error {
	bySymbol := map[string][]risk.Order{}
	rows, err := tx.QueryContext(ctx, "SELECT id,account,observation FROM broker_orders ORDER BY placed_at,id")
	if err != nil {
		return err
	}
	for rows.Next() {
		var o risk.Order
		var b, account string
		var id int64
		if err = rows.Scan(&id, &account, &b); err != nil {
			rows.Close()
			return err
		}
		if err = json.Unmarshal([]byte(b), &o); err != nil {
			rows.Close()
			return err
		}
		o.ID = id
		o.Account = account
		key := o.Account + "\x00" + o.Symbol
		bySymbol[key] = append(bySymbol[key], o)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	rows, err = tx.QueryContext(ctx, `SELECT r.round_trip_id,e.id,e.account,e.symbol,e.action,COALESCE(r.quantity,e.quantity),e.price,
 COALESCE(r.commission,e.commission),COALESCE(r.fees,e.fees),e.executed_at,e.source_row
 FROM round_trip_executions r JOIN executions e ON e.id=r.execution_id ORDER BY r.round_trip_id,e.executed_at,e.source_row,e.id`)
	if err != nil {
		return err
	}
	byTrade := map[int64][]positions.Execution{}
	for rows.Next() {
		var id, at int64
		var x positions.Execution
		if err = rows.Scan(&id, &x.ID, &x.Account, &x.Symbol, &x.Action, &x.Quantity, &x.Price, &x.Commission, &x.Fees, &at, &x.Row); err != nil {
			rows.Close()
			return err
		}
		x.At = time.UnixMicro(at)
		byTrade[id] = append(byTrade[id], x)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	entries := map[int64]*JournalInfo{}
	rows, err = tx.QueryContext(ctx, "SELECT j.round_trip_id,y.evidence,j.review,y.statement FROM ytt_trades j JOIN ytt_fills y ON j.opening=y.source_key")
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var evidence, review []byte
		var statement bool
		if err = rows.Scan(&id, &evidence, &review, &statement); err != nil {
			rows.Close()
			return err
		}
		if entries[id], err = journalInfo(evidence, review, statement); err != nil {
			rows.Close()
			return err
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for id, xs := range byTrade {
		result := risk.Derive(xs, bySymbol[xs[0].Account+"\x00"+xs[0].Symbol])
		if j := entries[id]; j != nil && result.Status == "unavailable" && result.StopPlacedAt == 0 {
			if fallback, ok := journalRisk(xs, j.Entry); ok {
				result = fallback
			}
		}
		b, err := json.Marshal(result)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO trade_initial_risk(round_trip_id,result) VALUES(?,?) ON CONFLICT(round_trip_id) DO UPDATE SET result=excluded.result", id, string(b)); err != nil {
			return err
		}
	}
	return nil
}
func (s *Store) InitialRisk(ctx context.Context, id int64) (*risk.Initial, error) {
	var b string
	if err := s.DB.QueryRowContext(ctx, "SELECT result FROM trade_initial_risk WHERE round_trip_id=?", id).Scan(&b); err != nil {
		return nil, err
	}
	var out risk.Initial
	err := json.Unmarshal([]byte(b), &out)
	return &out, err
}
func (s *Store) TradeOrders(ctx context.Context, t Trade) ([]risk.Order, error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT id,observation FROM broker_orders WHERE account=? AND symbol=? AND ((placed_at>=? AND placed_at<=?) OR id IN (SELECT value FROM json_each((SELECT json_extract(result,'$.entry_order_ids') FROM trade_initial_risk WHERE round_trip_id=?)))) ORDER BY placed_at,id", t.Account, t.Symbol, t.EntryAt, t.ExitAt, t.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []risk.Order{}
	for rows.Next() {
		var o risk.Order
		var id int64
		var b string
		if err = rows.Scan(&id, &b); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(b), &o); err != nil {
			return nil, err
		}
		o.ID = id
		out = append(out, o)
	}
	return out, rows.Err()
}
