package storage

import (
	"context"
	"time"
)

// BookEntry is independent of imported trades and references a shared tag.
type BookEntry struct {
	ID        int64  `json:"id"`
	Ticker    string `json:"ticker"`
	Date      string `json:"date"`
	Time      string `json:"time"`
	Tag       string `json:"tag"`
	TagID     int64  `json:"tag_id"`
	URL       string `json:"url"`
	CreatedAt int64  `json:"created_at"`
}

func (s *Store) BookEntries(ctx context.Context) ([]BookEntry, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT b.id,b.ticker,b.date,b.time,t.name,b.tag_id,b.url,b.created_at FROM book_entries b JOIN tags t ON t.id=b.tag_id ORDER BY b.date DESC,b.time DESC,b.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []BookEntry{}
	for rows.Next() {
		var e BookEntry
		if err := rows.Scan(&e.ID, &e.Ticker, &e.Date, &e.Time, &e.Tag, &e.TagID, &e.URL, &e.CreatedAt); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

// A repeated save returns the original entry without changing its tag or timestamp.
func (s *Store) AddBookEntry(ctx context.Context, e BookEntry) (BookEntry, bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return e, false, err
	}
	defer tx.Rollback()
	// Acquire the write lock before reading so simultaneous saves reuse the same tag.
	_, err = tx.ExecContext(ctx, `INSERT INTO tags(name) SELECT ? WHERE NOT EXISTS(SELECT 1 FROM tags WHERE name=? COLLATE NOCASE)`, e.Tag, e.Tag)
	if err != nil {
		return e, false, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT id,name FROM tags WHERE name=? COLLATE NOCASE ORDER BY id LIMIT 1`, e.Tag).Scan(&e.TagID, &e.Tag); err != nil {
		return e, false, err
	}
	e.CreatedAt = time.Now().Unix()
	result, err := tx.ExecContext(ctx, `INSERT INTO book_entries(ticker,date,time,tag_id,url,created_at) VALUES(?,?,?,?,?,?) ON CONFLICT(url,tag_id) DO NOTHING`, e.Ticker, e.Date, e.Time, e.TagID, e.URL, e.CreatedAt)
	if err != nil {
		return e, false, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return e, false, err
	}
	err = tx.QueryRowContext(ctx, `SELECT id,created_at FROM book_entries WHERE url=? AND tag_id=?`, e.URL, e.TagID).Scan(&e.ID, &e.CreatedAt)
	if err != nil {
		return e, false, err
	}
	return e, n > 0, tx.Commit()
}
