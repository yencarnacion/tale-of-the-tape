package importer

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"testing"
	"time"

	"tale-of-the-tape/internal/positions"
)

func TestParseBrokerPnL(t *testing.T) {
	data := []byte("Profits and Losses\nSymbol,Description,P/L Open,P/L %,P/L Day,P/L YTD,P/L Diff,Margin Req\n,OVERALL TOTALS,$0.00,0.00%,\"$607.80\",\"($126,201.47)\",$81.20,$0.00\n\nAccount Summary\nTotal Commissions & Fees YTD,\"$1,122.99\"\n")
	got, ok := parseBrokerPnL("2026/202607/2026-07-23-AccountStatement.csv", data)
	if !ok {
		t.Fatal("expected broker snapshot")
	}
	if got.StatementDate != "2026-07-23" || got.Day != 60780*positions.Scale/100 || got.YTD != -12620147*positions.Scale/100 || got.FeesYTD != 112299*positions.Scale/100 {
		t.Fatalf("unexpected snapshot: %+v", got)
	}
}

func TestZIPPreservesOrderSource(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	f, err := z.Create("nested/statement.csv")
	if err != nil {
		t.Fatal(err)
	}
	data := "Account Statement for TEST\nAccount Order History\nNotes,,Time Placed,Spread,Side,Qty,Pos Effect,Symbol,Exp,Strike,Type,PRICE,,TIF,Status\n,,9/4/26 09:44:05,STOCK,SELL,-100,TO CLOSE,ABC,,,STOCK,~,MKT,DAY,CANCELED\n,,,,,,,,,,,5.00,STP,STD,\nAccount Trade History\n"
	f.Write([]byte(data))
	z.Close()
	loc, _ := time.LoadLocation("America/New_York")
	p, err := ParseBytes("archive.zip", buf.Bytes(), loc)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Orders) != 1 || p.Orders[0].SourceFile != "nested/statement.csv" || p.Orders[0].SourceSHA != fmt.Sprintf("%x", sha256.Sum256([]byte(data))) || len(p.Orders[0].Raw) != 2 {
		t.Fatalf("%+v", p.Orders)
	}
}
