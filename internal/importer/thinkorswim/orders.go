package thinkorswim

import (
	"bytes"
	"encoding/csv"
	"io"
	"strconv"
	"strings"
	"tale-of-the-tape/internal/risk"
	"time"
)

// ParseOrders retains every order-history block, including unsupported rows.
// TOS exports stop conditions beneath an otherwise MKT/LMT parent row.
func ParseOrders(data []byte, loc *time.Location, account string) []risk.Order {
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	active := false
	var out []risk.Order
	var current *risk.Order
	flush := func() {
		if current != nil {
			out = append(out, *current)
			current = nil
		}
	}
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			if active {
				flush()
				out = append(out, risk.Order{Account: account, Warning: "Malformed order CSV: " + err.Error(), Raw: [][]string{row}})
			}
			continue
		}
		if len(row) == 0 {
			continue
		}
		line, _ := r.FieldPos(0)
		title := strings.TrimSpace(row[0])
		if title == "Account Order History" {
			flush()
			active = true
			continue
		}
		if !active {
			continue
		}
		if len(row) == 1 && title != "" {
			flush()
			active = false
			continue
		}
		if len(row) > 2 && strings.TrimSpace(row[2]) == "Time Placed" {
			continue
		}
		if len(row) < 15 {
			if strings.TrimSpace(strings.Join(row, "")) != "" {
				flush()
				out = append(out, risk.Order{Account: account, SourceRow: line, Raw: [][]string{row}, Warning: "Unsupported order row layout"})
			}
			continue
		}
		cell := func(i int) string { return strings.TrimSpace(row[i]) }
		if cell(2) != "" {
			flush()
			current = &risk.Order{Account: account, SourceRow: line, Raw: [][]string{row}, Symbol: strings.ToUpper(cell(7)), Side: strings.ToLower(cell(4)), PositionEffect: strings.ToUpper(cell(6)), OrderType: strings.ToUpper(cell(12)), Status: strings.ToUpper(cell(14))}
			stamp, err := time.ParseInLocation("1/2/06 15:04:05", cell(2), loc)
			if err != nil {
				current.Warning = "Invalid order time"
			} else {
				current.PlacedAt = stamp.UnixMicro()
			}
			q, err := strconv.ParseInt(strings.ReplaceAll(cell(5), ",", ""), 10, 64)
			current.Quantity = abs(q)
			if err != nil || q == 0 {
				current.Warning = "Invalid order quantity"
			}
			if cell(10) != "STOCK" || cell(3) != "STOCK" {
				current.Warning = "Unsupported instrument or spread"
			}
			if current.Side != "buy" && current.Side != "sell" {
				current.Warning = "Unsupported order side"
			}
			if strings.Contains(current.OrderType, "STP") {
				current.StopPrice, err = scaled(cell(11))
			} else if cell(11) != "~" {
				current.Price, err = scaled(cell(11))
			}
			if err != nil {
				current.Warning = "Invalid order price"
			}
		} else {
			if current == nil {
				current = &risk.Order{Account: account, SourceRow: line, Warning: "Orphan order continuation"}
			}
			current.Raw = append(current.Raw, row)
			if strings.HasPrefix(cell(3), "RE #") {
				current.Replacement = cell(3)
			}
			if strings.Contains(strings.ToUpper(cell(12)), "STP") {
				price, err := scaled(cell(11))
				if err != nil || price <= 0 {
					current.Warning = "Invalid stop price"
				} else if current.StopPrice != 0 && current.StopPrice != price {
					current.Warning = "Multiple stop conditions"
				} else {
					current.StopPrice = price
					current.OrderType = cell(12)
				}
			} else if strings.TrimSpace(strings.Join(row, "")) != "" {
				current.Warning = "Unsupported order continuation"
			}
		}
	}
	flush()
	return out
}
