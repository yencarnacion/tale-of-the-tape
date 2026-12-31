package importer

import (
	"archive/zip"
	"bytes"
	"tale-of-the-tape/internal/journalwire"
	"testing"
	"time"
)

func TestJournalValidation(t *testing.T) {
	at := time.Date(2025, 7, 2, 3, 0, 0, 0, time.UTC)
	d := journalwire.Day{Format: journalwire.Format, Date: "2025-07-01", Mode: "live", Fills: []journalwire.Fill{{Symbol: "XYZ", Quantity: 1, Price: 2000000, At: at.UnixMicro(), Key: "12345678901234567890123456789012"}}}
	b, e := journalwire.Encode(d)
	if e != nil {
		t.Fatal(e)
	}
	p, e := ParseBytes("x.zip", b, time.UTC)
	if e != nil || p.Journal == nil || p.Accepted != 1 {
		t.Fatal(e)
	}
	d.Fills = append(d.Fills, d.Fills[0])
	if _, e = journalwire.Encode(d); e == nil {
		t.Fatal("duplicate")
	}
	d.Fills = d.Fills[:1]
	d.Date = "2025-07-02"
	if _, e = journalwire.Encode(d); e == nil {
		t.Fatal("trading day")
	}
	for _, body := range []string{`{"format":"unsupported","date":"2025-01-01"}`, `{"format":"ytt-journal/v1","date":"2025-01-01","typo":1}`, `{}{}`} {
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		w, _ := z.Create("journal.json")
		w.Write([]byte(body))
		z.Close()
		if _, e := ParseBytes("bad.zip", buf.Bytes(), time.UTC); e == nil {
			t.Fatal("bad journal")
		}
	}
}
