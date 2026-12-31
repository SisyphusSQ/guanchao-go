package ricequant

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/fx"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/rqwire"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// CNYFixings 仅使用 econ.get_cny_reference_rate 的 spot（中间价）序列。
const CNYFixings Product = rqwire.Fixings

// FixingQuery 按 RQData 原始方向选择一个货币对和上海日期闭区间。没有值的自然日单列缺口。
type FixingQuery struct {
	Pair  fx.Pair
	Dates model.DateRange
}

func (q FixingQuery) field() string {
	name := string(q.Pair.Base) + "/" + string(q.Pair.Counter)
	if q.Pair.Base == "JPY" {
		return "100" + name
	}
	return name
}

func (q FixingQuery) scope() (gc.Scope, error) {
	if q.Dates.Validate() != nil || q.Pair.Validate() != nil {
		return gc.Scope{}, model.ErrInvalidRequest
	}
	if rqwire.FixingQuantity(q.field()) == 0 {
		return gc.Scope{}, model.ErrUnsupported
	}
	return gc.Scope{Market: model.MarketCN, Granularity: "day", Dates: &q.Dates}, nil
}

// ReportedFixing 是按来源字段和原始数量计价的中间价。
// Key.Date 为业务日期，不能推断定盘时刻、首次发布日期、修订或交割日。
type ReportedFixing struct {
	Key      fx.Key
	Field    string
	Quantity model.Decimal
	Rate     model.Decimal
}

// Convert 按原报直接折算同一对货币的数量和方向，返回带舍入说明的派生值。
func (r ReportedFixing) Convert(f fx.Format) (fx.Conversion, error) {
	return (fx.Reference{Pair: r.Key.Pair, Quantity: r.Quantity, Rate: r.Rate}).Convert(f)
}

var fixingEP = gc.NewEndpoint[FixingQuery, ReportedFixing]("fx.reported_cny_fixing", FixingQuery.scope)

// FixingEndpoint 请求人民币中间价原报，不具备历史时点版本回放语义。
func FixingEndpoint() *gc.Endpoint[FixingQuery, ReportedFixing] { ep := *fixingEP; return &ep }

func fetchFixings(ctx context.Context, q FixingQuery, cursor string) (gc.Page[ReportedFixing], error) {
	var page gc.Page[ReportedFixing]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, gc.ErrCursor)
	}
	field := q.field()
	req := rqwire.Request{Method: rqwire.Fixings, Start: string(q.Dates.Start), End: string(q.Dates.End), Fields: field, Tenor: "spot"}
	t, err := readCSV(ctx, req, "date", field)
	if err != nil {
		return page, err
	}
	if len(t.cols) != 2 {
		return page, model.ErrProtocol
	}
	out := &page.Result
	coverage := func(start, end model.Date) model.Coverage {
		return model.Coverage{Market: model.MarketCN, Dates: &model.DateRange{Start: start, End: end}}
	}
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Collected: &t.at, Coverage: coverage(q.Dates.Start, q.Dates.End)}
	fail := func(name string, cov model.Coverage, err *model.QueryError) {
		out.Failures = append(out.Failures, model.Failure{Object: name, Coverage: cov, Err: err})
	}

	// 没有版次列，同一业务日出现多行时不选其中任何一条。
	type cell struct {
		value model.Decimal
		err   *model.QueryError
	}
	rows := make(map[model.Date]cell)
	for n := 1; ; n++ {
		if err := ctx.Err(); err != nil {
			return gc.Page[ReportedFixing]{}, err
		}
		row, readErr := t.rd.Read()
		if readErr == io.EOF {
			break
		}
		var day model.Date
		if t.cols["date"] < len(row) {
			day = model.Date(row[t.cols["date"]])
		}
		// CSV 解析中断仍可能返回已完整读取的日期列，先隔离同日旧值。
		_, duplicate := rows[day]
		if duplicate {
			rows[day] = cell{err: model.NewError(model.ErrData, ErrHistory)}
		}
		malformed := errors.Is(readErr, csv.ErrFieldCount)
		if readErr != nil && !malformed {
			fail(fmt.Sprintf("row.%d", n), out.Meta.Coverage, model.NewError(model.ErrParse, gc.ErrTruncated))
			break
		}
		if day.Validate() != nil || !q.Dates.Contains(day) {
			fail(fmt.Sprintf("row.%d", n), out.Meta.Coverage, model.NewError(model.ErrData, model.ErrInvalidTime))
			continue
		}
		if duplicate {
			continue
		}
		if malformed {
			rows[day] = cell{err: model.NewError(model.ErrProtocol, nil)}
			continue
		}
		raw := row[t.cols[field]]
		if raw == "" {
			rows[day] = cell{err: model.NewError(model.ErrNotCovered, nil)}
			continue
		}
		value, err := model.ParseDecimal(raw)
		if err != nil || value.Sign() <= 0 {
			rows[day] = cell{err: model.NewError(model.ErrData, fx.ErrPrice)}
			continue
		}
		rows[day] = cell{value: value}
	}
	if len(rows) == 0 && len(out.Failures) == 0 {
		out.Completeness = model.NotCovered
		return page, nil
	}

	// 缺报按连续自然日归并。仅按已返回的日期遍历，绝不以早期报价填补。
	object := string(q.Pair.Base) + "." + string(q.Pair.Counter)
	next := q.Dates.Start
	gap := func(last model.Date) {
		fail(object, coverage(next, last), model.NewError(model.ErrNotCovered, fx.ErrDate))
	}
	for _, day := range slices.Sorted(maps.Keys(rows)) {
		if err := ctx.Err(); err != nil {
			return gc.Page[ReportedFixing]{}, err
		}
		if day > next {
			last, _ := day.AddDays(-1)
			gap(last)
		}
		if day != q.Dates.End {
			next, _ = day.AddDays(1)
		} else {
			next = ""
		}
		meta := out.Meta
		meta.Coverage = coverage(day, day)
		x := rows[day]
		if x.err != nil {
			fail(object, meta.Coverage, x.err)
			continue
		}
		key := fx.Key{Market: model.MarketCN, Channel: rqwire.Fixings, Kind: fx.CNYFixing, Pair: q.Pair, Date: day, Zone: "Asia/Shanghai"}
		v := ReportedFixing{Key: key, Field: field, Quantity: model.DecimalFromInt(rqwire.FixingQuantity(field)), Rate: x.value}
		out.Records = append(out.Records, model.Record[ReportedFixing]{Value: v, Meta: &meta})
	}
	if next != "" && len(rows) > 0 {
		gap(q.Dates.End)
	}
	switch {
	case len(out.Failures) == 0:
		out.Completeness = model.Complete
	case len(out.Records) == 0:
		out.Completeness = model.Failed
	default:
		out.Completeness = model.Partial
	}
	return page, nil
}
