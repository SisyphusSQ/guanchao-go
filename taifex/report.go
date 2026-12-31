package taifex

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type fields map[string]json.RawMessage

// 按 OAS 原字段接收字符串。缺列和 JSON null 不能当成原报空串。
func (f fields) text(name string) (string, bool) {
	raw := f[name]
	var s string
	if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	return strings.TrimSpace(s), true
}

func (k Key) label() string {
	suffix := ".regular"
	if k.Session == AfterHours {
		suffix = ".after_hours"
	}
	return string(k.Product) + "." + k.Month + suffix
}

// 单个字段损坏不应抹掉同一行可独立核对的其他原报。
func (f fields) report(k Key, day model.Date, out *model.Result[Report], coverage model.Coverage) Report {
	r := Report{Key: k, Day: day, Zone: "Asia/Taipei", Per: "troy_ounce", Size: 1}
	currency := model.CurrencyUSD
	if k.Product == Brent {
		r.Per, r.Size, currency = "barrel", 200, "TWD"
	}
	r.Currency = currency
	fail := func(name string, kind model.ErrorKind) {
		out.Failures = append(out.Failures, model.Failure{Object: k.label() + "." + name, Coverage: coverage, Err: model.NewError(kind, nil)})
	}
	value := func(name string, unit model.Unit, required bool) *model.Value {
		s, ok := f.text(name)
		if !ok {
			fail(name, model.ErrProtocol)
			return nil
		}
		var c model.Currency
		if unit == model.UnitCurrency {
			c = currency
		}
		placeholders := []string{"-"}
		if name == "SettlementPrice" && k.Session == AfterHours {
			// 日表以字符串 NULL 表示盘后无单独结算价。JSON null 仍由 text 拒绝。
			placeholders = append(placeholders, "NULL")
		}
		v, err := model.ParseValue(s, unit, c, placeholders...)
		if err != nil {
			fail(name, model.ErrParse)
			return nil
		}
		if v.Number == nil {
			if required {
				fail(name, model.ErrNotCovered)
			}
		} else if unit == model.UnitContract && (v.Number.Sign() < 0 || !v.Number.Rat().IsInt()) {
			fail(name, model.ErrData)
			return nil
		}
		return &v
	}
	r.Volume = value("Volume", model.UnitContract, true)
	r.OpenInterest = value("OpenInterest", model.UnitContract, k.Session == Regular)
	// 零成交时可以没有成交价，不能把结算价、昨收或零写成成交。
	traded := r.Volume == nil || r.Volume.Number == nil || r.Volume.Number.Sign() != 0
	r.Open = value("Open", model.UnitCurrency, traded)
	r.High = value("High", model.UnitCurrency, traded)
	r.Low = value("Low", model.UnitCurrency, traded)
	r.Last = value("Last", model.UnitCurrency, traded)
	r.SettlementPrice = value("SettlementPrice", model.UnitCurrency, k.Session == Regular)
	return r
}

func decode(ctx context.Context, raw []byte, q Query, out *model.Result[Report]) error {
	var rows []json.RawMessage
	if json.Unmarshal(raw, &rows) != nil || rows == nil {
		return model.ErrParse
	}
	type identity struct {
		Key
		day model.Date
	}
	byID := map[identity]fields{}
	days := map[Key][]model.Date{}
	wanted := make(map[Key]bool, len(q.Keys))
	for _, k := range q.Keys {
		wanted[k] = true
	}
	invalid := func(i int, reason model.ErrorKind) {
		out.Failures = append(out.Failures, model.Failure{Object: "row." + strconv.Itoa(i+1), Coverage: out.Meta.Coverage, Err: model.NewError(reason, nil)})
	}
	for i, rawRow := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		var f fields
		if strictjson.DecodeExtensible(rawRow, &f) != nil {
			invalid(i, model.ErrParse)
			continue
		}
		product, ok := f.text("Contract")
		if !ok || product == "" {
			invalid(i, model.ErrProtocol)
			continue
		}
		if product != string(Gold) && product != string(Brent) {
			continue
		}
		month, ok := f.text("ContractMonth(Week)")
		if !ok || month == "" {
			invalid(i, model.ErrProtocol)
			continue
		}
		// 跨月价差有独立合约标识，不能拆成两个单月成交。
		if !wanted[Key{Product(product), month, Regular}] && !wanted[Key{Product(product), month, AfterHours}] {
			continue
		}
		session, ok := f.text("TradingSession")
		if !ok || Session(session) != Regular && Session(session) != AfterHours {
			invalid(i, model.ErrProtocol)
			continue
		}
		k := Key{Product(product), month, Session(session)}
		if !wanted[k] {
			continue
		}
		rawDay, _ := f.text("Date")
		t, err := time.Parse("20060102", rawDay)
		if err != nil || t.Year() == 0 {
			invalid(i, model.ErrProtocol)
			continue
		}
		day := model.Date(t.Format(time.DateOnly))
		id := identity{k, day}
		if _, dup := byID[id]; dup {
			byID[id] = nil
			continue
		}
		byID[id] = f
		days[k] = append(days[k], day)
	}
	for _, k := range q.Keys {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(days[k]) == 0 {
			out.Failures = append(out.Failures, model.Failure{Object: k.label(), Coverage: out.Meta.Coverage, Err: model.NewError(model.ErrNotCovered, nil)})
		}
		slices.Sort(days[k])
		for _, d := range days[k] {
			meta := out.Meta
			meta.Coverage.Dates = &model.DateRange{Start: d, End: d}
			f := byID[identity{k, d}]
			if f == nil {
				out.Failures = append(out.Failures, model.Failure{Object: k.label(), Coverage: meta.Coverage, Err: model.NewError(model.ErrData, guanchao.ErrKeyConflict)})
				continue
			}
			v := f.report(k, d, out, meta.Coverage)
			out.Records = append(out.Records, model.Record[Report]{Meta: &meta, Value: v})
		}
	}
	out.Completeness = model.Complete
	if len(out.Records) == 0 {
		out.Completeness = model.Failed
	} else if len(out.Failures) > 0 {
		out.Completeness = model.Partial
	}
	return nil
}
