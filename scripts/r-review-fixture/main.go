// Creates a new, synthetic database for the R review browser check.
// Never opens an existing journal. Prints only the generated database path.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"tale-of-the-tape/internal/positions"
	"tale-of-the-tape/internal/risk"
	"tale-of-the-tape/internal/storage"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	dir, err := os.MkdirTemp("", "tott-synthetic-r-review-")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "synthetic.db")
	st, err := storage.Open(path, time.Second)
	if err != nil {
		return err
	}
	defer st.Close()
	ctx := context.Background()
	start := time.Date(2025, 2, 1, 15, 0, 0, 0, time.UTC)
	var xs []positions.Execution
	// Eight repetitions of -1.5R, +0.5R, +2.5R, -0.5R: +8R total.
	for i := 0; i < 33; i++ {
		at := start.AddDate(0, 0, i/2).Add(time.Duration(i%2) * time.Hour)
		if i == 32 {
			at = start.AddDate(0, -1, 0)
		}
		price := []int64{8_500_000, 10_500_000, 12_500_000, 9_500_000}[i%4]
		xs = append(xs, positions.Execution{Account: "SYNTHETIC", Symbol: "TEST", Action: "buy", Quantity: 100, Price: 10_000_000, At: at, Row: 2*i + 1}, positions.Execution{Account: "SYNTHETIC", Symbol: "TEST", Action: "sell", Quantity: 100, Price: price, At: at.Add(time.Minute), Row: 2*i + 2})
	}
	if _, _, err = st.Commit(ctx, "synthetic-r-review-v1", "synthetic.csv", xs, nil); err != nil {
		return err
	}
	trades, err := st.Trades(ctx, time.Time{}, time.Time{})
	if err != nil {
		return err
	}
	for _, tr := range trades {
		at := time.UnixMicro(tr.EntryAt)
		if at.Month() != time.February {
			continue
		}
		dollars := int64(100_000_000)
		b, err := json.Marshal(risk.Initial{Status: "reconstructed", Dollars: &dollars, HasLaterAdds: at.Day()%2 == 1 && at.Hour() == 15})
		if err != nil {
			return err
		}
		if _, err = st.DB.Exec("INSERT INTO trade_initial_risk(round_trip_id,result) VALUES(?,?) ON CONFLICT(round_trip_id) DO UPDATE SET result=excluded.result", tr.ID, string(b)); err != nil {
			return err
		}
		if err = st.SaveExcursion(ctx, tr.ID, storage.Excursion{MFE: 300_000_000, MAE: -200_000_000, Completeness: "complete"}); err != nil {
			return err
		}
		if at.Day() <= 2 {
			if _, err = st.EnsureTradeTag(ctx, tr.ID, "Synthetic setup", "#58a6ff"); err != nil {
				return err
			}
		}
	}
	fmt.Println(path)
	return nil
}
