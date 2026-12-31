package moneytree

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// ErrMissingAmount 表示来源允许的成交额空值。公共日线要求量额齐全，不能补零或推算。
var ErrMissingAmount = errors.New("moneytree empty amount")

var (
	header       = []string{"symbol", "trade_date", "open", "high", "low", "close", "pre_close", "change", "pct_chg", "vol", "amount"}
	sourceSymbol = regexp.MustCompile(`^[0-9]{6}\.(SH|SZ|BJ)$`)
)

type snapshot struct {
	day       model.Date
	collected model.Instant
	rows      map[string][]line
}

type line struct {
	day                                              model.Date
	number                                           int
	open, high, low, close, preClose, volume, amount string
}

// 整表只先核实结构、身份与日期。区间外的历史价格异常不应使本次查询失败。
func (p *provider) parseCSV(ctx context.Context, s part, body []byte) (*snapshot, *Location) {
	at, err := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, &Location{s.number, 0, "collected", model.ErrData}
	}
	t, err := table.Read(bytes.NewReader(body), table.Options{Format: table.CSV})
	if err != nil {
		var pos *table.Error
		var n int
		if errors.As(err, &pos) {
			n = pos.Row
		}
		// 不把不完整的表交给归并逻辑，只保留安全的表格失败原因。
		for _, cause := range []error{table.ErrHeader, table.ErrWidth, table.ErrEncoding, table.ErrLimit} {
			if errors.Is(err, cause) {
				return nil, &Location{s.number, n, "csv", model.NewError(model.ErrParse, cause)}
			}
		}
		return nil, &Location{s.number, n, "csv", model.ErrParse}
	}
	// 按列名映射，允许列重排和无关扩展。复权文件拥有同名价格列，必须明确拒绝。
	index := make(map[string]int, len(t.Header))
	for i, key := range t.Header {
		switch key {
		case "adjust", "adj_factor", "adjust_anchor_factor":
			return nil, &Location{s.number, 1, "basis", model.NewError(model.ErrProtocol, stock.ErrPriceBasis)}
		}
		index[key] = i
	}
	for _, name := range header {
		if _, ok := index[name]; !ok {
			return nil, &Location{s.number, 1, name, model.ErrProtocol}
		}
	}
	snap := &snapshot{day: s.dates.Start, collected: at, rows: make(map[string][]line)}
	for _, r := range t.Rows {
		if err := ctx.Err(); err != nil {
			return nil, &Location{s.number, r.Number, "csv", err}
		}
		cell := func(name string) string { return r.Cells[index[name]].Raw }
		id, stamp := cell("symbol"), cell("trade_date")
		if !sourceSymbol.MatchString(id) || !p.byDate && id != s.symbol {
			return nil, &Location{s.number, r.Number, "symbol", model.ErrProtocol}
		}
		if len(stamp) != 8 {
			return nil, &Location{s.number, r.Number, "trade_date", model.ErrProtocol}
		}
		day, err := model.ParseDate(stamp[:4] + "-" + stamp[4:6] + "-" + stamp[6:])
		if err != nil || p.byDate && day != snap.day {
			return nil, &Location{s.number, r.Number, "trade_date", model.ErrProtocol}
		}
		if p.symbols[id] && s.dates.Contains(day) {
			snap.rows[id] = append(snap.rows[id], line{day: day, number: r.Number,
				open: cell("open"), high: cell("high"), low: cell("low"), close: cell("close"),
				preClose: cell("pre_close"), volume: cell("vol"), amount: cell("amount")})
		}
	}
	return snap, nil
}

func (l line) daily(id model.InstrumentID, s part) (stock.DailyInput, *Location) {
	in := stock.DailyInput{ID: id, Date: l.day, Basis: stock.Unadjusted, Status: stock.Provisional, Version: s.version,
		Lot: &model.QuantitySpec{Per: model.UnitLot, Unit: model.UnitShare, Multiplier: model.DecimalFromInt(100)}}
	for _, f := range []struct {
		key, raw string
		value    *model.Value
		unit     model.Unit
		currency model.Currency
	}{
		{"open", l.open, &in.Open, model.UnitCurrency, model.CurrencyCNY},
		{"high", l.high, &in.High, model.UnitCurrency, model.CurrencyCNY},
		{"low", l.low, &in.Low, model.UnitCurrency, model.CurrencyCNY},
		{"close", l.close, &in.Close, model.UnitCurrency, model.CurrencyCNY},
		{"vol", l.volume, &in.Volume, model.UnitLot, ""},
		{"amount", l.amount, &in.Amount, model.UnitThousand, model.CurrencyCNY},
	} {
		if f.raw == "" && f.key == "amount" {
			return in, &Location{s.number, l.number, "amount", model.NewError(model.ErrData, ErrMissingAmount)}
		}
		n, err := model.ParseDecimal(f.raw)
		if err != nil {
			return in, &Location{s.number, l.number, f.key, model.NewError(model.ErrData, err)}
		}
		*f.value = model.Value{Number: &n, Unit: f.unit, Currency: f.currency}
	}
	if _, err := stock.NormalizeDaily(in); err != nil {
		var field *stock.FieldError
		name := "daily"
		if errors.As(err, &field) {
			name = field.Field
			if name == "volume" {
				name = "vol"
			}
		}
		return in, &Location{s.number, l.number, name, err}
	}
	return in, nil
}

func (l line) observation(id model.InstrumentID, s part) Observation {
	return Observation{ID: id, Date: l.day, Page: s.number, Row: l.number, Version: s.version,
		Open: l.open, High: l.high, Low: l.low, Close: l.close, Volume: l.volume, Amount: l.amount}
}
