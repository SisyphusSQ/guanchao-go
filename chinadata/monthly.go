// Package chinadata 按公开文档读取本人已获权的 ChinaData 月度 JSON 快照。没有网络入口。
package chinadata

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// Source 指独立整理方 ChinaData，不表示直连国家统计局或中国人民银行。
	Source = "chinadata"
	zone   = "Asia/Shanghai"
)

// Product 为 ChinaData 数据集标识。每项独立选择和准入。
type Product string

const (
	M1YoY       Product = "china-m1-money-supply-yoy" // M1 月末同比百分值，非余额。
	M2Balance   Product = "china-m2-money-supply"     // M2 月末余额。
	TSFStock    Product = "china-tsf-stock"           // 社会融资规模月末存量。
	TSFFlow     Product = "china-tsf-flow"            // 整理方按年内累计值差分的社融当月增量。
	NewRMBLoans Product = "china-new-rmb-loans"       // 整理方按年内累计值差分的当月新增人民币贷款。
)

// Observation 保留数据集原题、原始来源、说明、单位和直接交付的读数。
// 月末余额及其同比的 Period 为月末单日。FromYTD 表示 ChinaData 按年内累计值差分，
// 此时 Period 为整个自然月。Month 是观察月，不是该值首次可知的时间。
type Observation struct {
	Product                             Product
	Title, Source, Description, RawUnit string
	Month, Zone                         string
	Period                              model.DateRange
	FromYTD                             bool
	Reported                            model.Value
}

type dataset struct {
	ID, Slug                                    Product
	Title, Description, Source, Unit, Frequency string
	IsComparison                                *bool
	Data                                        []json.RawMessage
}

func (p Product) identify(d dataset) (model.Value, error) {
	var v model.Value
	if d.ID != p || d.Slug != p || strings.TrimSpace(d.Title) == "" || d.Frequency != "monthly" ||
		d.IsComparison == nil || *d.IsComparison || d.Data == nil {
		return v, model.ErrProtocol
	}
	publisher, unit := "People's Bank of China", "100 Million CNY"
	v.Unit, v.Currency = model.UnitHundredMillion, model.CurrencyCNY
	switch p {
	case M1YoY:
		publisher, unit = "National Bureau of Statistics", "% YoY"
		v.Unit, v.Currency = model.UnitPercent, ""
	case M2Balance:
		publisher = "People's Bank of China (PBC)"
	case TSFStock:
		unit = "Trillion RMB"
		v.Unit = model.UnitTrillion
	}
	if d.Source != publisher {
		return v, model.ErrProtocol
	}
	if d.Unit != unit {
		return v, model.NewError(model.ErrData, model.ErrUnitMismatch)
	}
	return v, nil
}

// ReadMonthly 读取一份本人已获权使用的完整 JSON，对指定产品按请求顺序选月。
// months 为非空且不重复的 YYYY-MM 列表，collected 须为该快照的实际取得时刻。
// 只核对当前快照，不推断当时的披露或修订版本。引用时须保留原始来源、
// 资料名及说明、ChinaData 数据集网址和取得日期，并遵守原始资料使用条件。
func ReadMonthly(ctx context.Context, raw []byte, product Product, months []string, collected model.Instant) (model.Result[Observation], error) {
	var out model.Result[Observation]
	if err := ctx.Err(); err != nil {
		return out, err
	}
	switch product {
	case M1YoY, M2Balance, TSFStock, TSFFlow, NewRMBLoans:
	default:
		return out, model.ErrUnsupported
	}
	if len(months) == 0 || collected.String() == "" {
		return out, model.ErrInvalidRequest
	}
	seen := make(map[string]bool, len(months))
	for _, month := range months {
		m, err := time.Parse("2006-01", month)
		if err != nil || m.Year() == 0 || seen[month] {
			return out, model.ErrInvalidRequest
		}
		seen[month] = true
	}
	if !utf8.Valid(raw) {
		return out, model.ErrParse
	}
	out.Meta = model.Provenance{Source: Source, Method: model.MethodFile, Origin: model.OriginRaw, Precision: model.PrecisionUnknown, Collected: &collected, Coverage: model.Coverage{Market: model.MarketCN}}
	if err := product.decode(ctx, raw, months, &out); err != nil {
		return model.Result[Observation]{}, err
	}
	return out, out.Err()
}

func (p Product) decode(ctx context.Context, body []byte, months []string, r *model.Result[Observation]) error {
	var envelope struct {
		Success bool
		Data    dataset
	}
	if err := strictjson.DecodeExtensible(body, &envelope); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return model.NewError(model.ErrParse, gc.ErrTruncated)
		}
		return model.ErrParse
	}
	if !envelope.Success {
		return model.ErrProtocol
	}
	d := envelope.Data
	unit, err := p.identify(d)
	if err != nil {
		return err
	}
	today, err := model.DateAt(r.Meta.Collected.Time(), zone)
	if err != nil {
		return err
	}
	fail := func(name string, dates *model.DateRange, kind model.ErrorKind, cause error) {
		r.Failures = append(r.Failures, model.Failure{Object: name, Coverage: model.Coverage{Market: model.MarketCN, Dates: dates}, Err: model.NewError(kind, cause)})
	}
	// 同月多行没有修订顺序。先检查月份，不能按行序选取一个版本。
	type point struct {
		Date  string
		Value json.RawMessage
	}
	byMonth := make(map[string]point, len(d.Data))
	var first, last string
	for i, raw := range d.Data {
		if err := ctx.Err(); err != nil {
			return err
		}
		var rec point
		if json.Unmarshal(raw, &rec) != nil {
			fail("row."+strconv.Itoa(i+1), nil, model.ErrProtocol, nil)
			continue
		}
		t, err := time.Parse("2006-01", rec.Date)
		if err != nil || t.Year() == 0 {
			fail("row."+strconv.Itoa(i+1), nil, model.ErrData, model.ErrInvalidTime)
			continue
		}
		if first == "" || rec.Date < first {
			first = rec.Date
		}
		last = max(last, rec.Date)
		if _, ok := byMonth[rec.Date]; ok {
			byMonth[rec.Date] = point{}
		} else {
			byMonth[rec.Date] = rec
		}
	}
	fromYTD := p == TSFFlow || p == NewRMBLoans
	outside := 0
	for _, month := range months {
		if err := ctx.Err(); err != nil {
			return err
		}
		start, _ := time.Parse("2006-01", month)
		end := model.Date(start.AddDate(0, 1, -1).Format(time.DateOnly))
		period := model.DateRange{Start: end, End: end}
		if fromYTD {
			period.Start = model.Date(month + "-01")
		}
		rec, ok := byMonth[month]
		switch {
		case !ok && (month < first || month > last):
			outside++
			fail("month", &period, model.ErrNotCovered, nil)
			continue
		case !ok:
			fail("month", &period, model.ErrNotCovered, macro.ErrPeriod)
			continue
		case rec.Date == "":
			fail("month", &period, model.ErrData, gc.ErrKeyConflict)
			continue
		case end > today:
			fail("month", &period, model.ErrData, model.ErrInvalidTime)
			continue
		case len(rec.Value) == 0:
			fail("value", &period, model.ErrProtocol, nil)
			continue
		}
		value := unit
		if string(rec.Value) == "null" {
			value.Missing = model.MissingEmpty
			fail("value", &period, model.ErrNotCovered, macro.ErrMissingValue)
		} else {
			n, err := model.ParseDecimal(string(rec.Value))
			if err != nil {
				fail("value", &period, model.ErrParse, err)
				continue
			}
			if (p == TSFStock || p == M2Balance) && n.Sign() < 0 {
				fail("value", &period, model.ErrData, model.ErrInvalidValue)
				continue
			}
			value.Number = &n
		}
		v := Observation{Product: p, Title: d.Title, Source: d.Source, Description: d.Description, RawUnit: d.Unit, Month: month, Zone: zone, Period: period, FromYTD: fromYTD, Reported: value}
		meta := r.Meta
		meta.Coverage.Dates = &period
		r.Records = append(r.Records, model.Record[Observation]{Value: v, Meta: &meta})
	}
	switch {
	case len(r.Failures) == 0:
		r.Completeness = model.Complete
	case len(r.Records) != 0:
		r.Completeness = model.Partial
	case outside == len(r.Failures):
		r.Completeness = model.NotCovered
		r.Failures = nil
	default:
		r.Completeness = model.Failed
	}
	return nil
}
