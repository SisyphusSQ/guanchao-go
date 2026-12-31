package nbu

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type key struct {
	day   model.Date
	metal Metal
}
type fields map[string]json.RawMessage

func date(raw json.RawMessage) (model.Date, error) {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return "", model.ErrProtocol
	}
	t, err := time.Parse("02.01.2006", s)
	if err != nil {
		return "", model.ErrParse
	}
	return model.ParseDate(t.Format(time.DateOnly))
}

func (f fields) read(k key) (Reference, *model.QueryError) {
	if f == nil {
		return Reference{}, model.NewError(model.ErrNotCovered, nil)
	}
	if string(f["r030"]) != identifiers[k.metal] || string(f["units"]) != "1" {
		return Reference{}, model.NewError(model.ErrProtocol, nil)
	}
	calc, err := date(f["calcdate"])
	if err != nil || calc > k.day {
		return Reference{}, model.NewError(model.ErrData, err)
	}
	// 对一个计价单位，来源的整份金额与每单位金额必须相等。
	price, err := model.ParseValue(string(f["rate"]), model.UnitCurrency, "UAH", "null")
	if err != nil {
		return Reference{}, model.NewError(model.ErrParse, err)
	}
	if price.Number == nil {
		return Reference{}, model.NewError(model.ErrNotCovered, nil)
	}
	unit, err := model.ParseDecimal(string(f["rate_per_unit"]))
	if err != nil || price.Number.Sign() <= 0 || price.Number.Cmp(unit) != 0 {
		return Reference{}, model.NewError(model.ErrData, err)
	}
	return Reference{Effective: k.day, Calculated: calc, Zone: "Europe/Kyiv", Metal: k.metal, Numeric: identifiers[k.metal], Per: "troy_ounce", Price: price}, nil
}

func decode(ctx context.Context, raw []byte, q Query, out *model.Result[Reference]) error {
	var rows []fields
	if err := strictjson.Decode(raw, &rows); err != nil {
		if errors.Is(err, strictjson.ErrDuplicateMember) {
			return model.NewError(model.ErrData, guanchao.ErrKeyConflict)
		}
		return model.ErrParse
	}
	if rows == nil {
		return model.ErrProtocol
	}
	span := q.span()
	seen := map[key]fields{}
	for _, f := range rows {
		var m Metal
		if json.Unmarshal(f["cc"], &m) != nil || m == "" {
			return model.ErrProtocol
		}
		if !slices.Contains(q.Metals, m) {
			continue
		}
		d, err := date(f["exchangedate"])
		if err != nil || !span.Contains(d) {
			return model.ErrProtocol
		}
		k := key{d, m}
		if _, dup := seen[k]; dup {
			seen[k] = nil
			continue
		}
		seen[k] = f
	}
	for _, d := range q.Dates {
		if err := ctx.Err(); err != nil {
			return err
		}
		meta := out.Meta
		meta.Coverage.Dates = &model.DateRange{Start: d, End: d}
		for _, m := range q.Metals {
			k := key{d, m}
			f, exists := seen[k]
			item, failure := f.read(k)
			if exists && f == nil {
				failure = model.NewError(model.ErrData, guanchao.ErrKeyConflict)
			}
			if failure != nil {
				out.Failures = append(out.Failures, model.Failure{Object: string(m), Coverage: meta.Coverage, Err: failure})
				continue
			}
			out.Records = append(out.Records, model.Record[Reference]{Meta: &meta, Value: item})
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
