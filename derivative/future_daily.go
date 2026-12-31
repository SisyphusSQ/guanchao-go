package derivative

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// ErrSettlementMissing 表示缺少正式的当日结算，已知报价仍可单独读取。
var ErrSettlementMissing = fmt.Errorf("daily settlement unavailable: %w", model.ErrNotCovered)

// DailyQuery 按品种查询一张日表。可指定完整合约代码或已登记别名及合约月。
type DailyQuery struct {
	FutureDay
	AsOf  time.Time
	Code  string
	Month string
}

// FutureDaily 是具体月份合约的一行日行情。RawCode 是原表的代码或交割月份。
// 六项价格和参考价均按 Spec.Rule.PriceUnit 解释，空指针表示未提供。
// 成交额保留自有表中的人民币万元，按元换算可用 Amount.Convert(model.UnitCurrency,nil)。
type FutureDaily struct {
	FutureReport
	Spec                         Specification
	RawCode                      string
	Row                          int
	PreviousSettlement           *model.Decimal
	Open, High, Low, Close       *model.Decimal
	Settlement                   *model.Decimal
	ReferencePrice               *model.Decimal
	Volume, Amount               model.Value
	OpenInterest, InterestChange model.Value
}

// 各场所自有文件的投影顺序一致，列名及代码栏语义分别确定，不能按列号猜字段。
func dailyColumns(venue model.Venue, referenceOnly bool) ([]table.Column, error) {
	var labels string
	switch venue {
	case model.VenueSHFE, model.VenueINE:
		labels = "交割月份 前结算 今开盘 最高价 最低价 收盘价 结算价 成交手 成交额 持仓手 持仓变化"
	case model.VenueCZCE:
		labels = "合约代码 昨结算 今开盘 最高价 最低价 今收盘 今结算 成交量(手) 成交额(万元) 持仓量 增减量"
	case model.VenueCFFEX:
		labels = "合约代码 前结算 今开盘 最高价 最低价 今收盘 今结算 成交量 成交金额 持仓量 持仓变化"
	case model.VenueGFEX:
		labels = "合约 前结算价 开盘价 最高价 最低价 收盘价 结算价 成交量 成交额 持仓量 持仓量变化"
	default:
		return nil, model.ErrUnsupported
	}
	if referenceOnly {
		if venue != model.VenueSHFE && venue != model.VenueINE {
			return nil, model.ErrInvalidRequest
		}
		labels = strings.Replace(labels, "结算价", "结算参考价", 1)
	}
	var cols []table.Column
	for _, label := range strings.Fields(labels) {
		cols = append(cols, table.Column{Name: label})
	}
	cols[0].Kind = table.Text
	return cols, nil
}

var groupedDecimal = regexp.MustCompile(`^[+-]?[0-9]{1,3}(,[0-9]{3})+(\.[0-9]+)?$`)

func numberText(cell table.Cell) string {
	raw := strings.TrimSpace(cell.Text)
	if strings.Contains(raw, ",") && groupedDecimal.MatchString(raw) {
		raw = strings.ReplaceAll(raw, ",", "")
	}
	return raw
}

func futureNumber(cell table.Cell, unit model.Unit, allowNegative bool) (model.Value, error) {
	var currency model.Currency
	if unit == model.UnitTenThousand {
		currency = model.CurrencyCNY
	}
	v, err := model.ParseValue(numberText(cell), unit, currency, "-", "--")
	if err != nil {
		return model.Value{}, model.NewError(model.ErrParse, err)
	}
	if n := v.Number; n != nil && (!allowNegative && n.Sign() < 0 || unit == model.UnitLot && !n.Rat().IsInt()) {
		return model.Value{}, model.ErrInvalidValue
	}
	return v, nil
}

func (r Rule) checkQuote(unit string, basis Counting) error {
	if r.PriceUnit != unit || r.Currency != model.CurrencyCNY ||
		basis != "" && (r.OpenInterest == "单边" || r.OpenInterest == "双边") && r.OpenInterest != string(basis) {
		return model.ErrUnitMismatch
	}
	return nil
}

func (s futureSheet) prices(row table.Row, spec Specification) (FutureDaily, int, error) {
	quote := FutureDaily{FutureReport: s.FutureReport.clone(), Spec: spec, RawCode: row.Cells[0].Raw, Row: row.Number}
	if err := spec.Rule.checkQuote(s.priceUnit, s.PositionBasis); err != nil {
		return quote, 0, err
	}
	// 价格按规格中的元/吨、指数点等原始单位保存，不当作人民币成交额换算。
	var prices [6]*model.Decimal
	for i, cell := range row.Cells[1:7] {
		raw := numberText(cell)
		if raw == "" || raw == "-" || raw == "--" {
			continue
		}
		v, err := model.ParseDecimal(raw)
		if err != nil {
			return quote, cell.Column, model.NewError(model.ErrParse, err)
		}
		prices[i] = &v
	}
	quote.PreviousSettlement = prices[0]
	quote.Open, quote.High, quote.Low, quote.Close = prices[1], prices[2], prices[3], prices[4]
	if s.referenceOnly {
		quote.ReferencePrice = prices[5]
	} else {
		quote.Settlement = prices[5]
	}
	for _, n := range []*model.Decimal{quote.Open, quote.High, quote.Low, quote.Close} {
		if n != nil && (quote.Low != nil && n.Cmp(*quote.Low) < 0 || quote.High != nil && n.Cmp(*quote.High) > 0) {
			return quote, 0, model.ErrInvalidValue
		}
	}
	for i, field := range []struct {
		dst    *model.Value
		unit   model.Unit
		signed bool
	}{
		{&quote.Volume, model.UnitLot, false}, {&quote.Amount, model.UnitTenThousand, false},
		{&quote.OpenInterest, model.UnitLot, false}, {&quote.InterestChange, model.UnitLot, true},
	} {
		cell := row.Cells[i+7]
		v, err := futureNumber(cell, field.unit, field.signed)
		if err != nil {
			return quote, cell.Column, err
		}
		*field.dst = v
	}
	return quote, 0, nil
}

func (s futureSheet) contractCode(raw string) string {
	if s.Venue == model.VenueSHFE || s.Venue == model.VenueINE {
		return s.Product + raw
	}
	return raw
}

// Daily 返回指定交易日、品种和可知版本的日表。缺正式结算时保留原行情并返回部分成功。
// 输入中的小计、合计不能代替某月合约。重复而矛盾的同一合约不取任一行。
func (b *Futures) Daily(ctx context.Context, q DailyQuery) (model.Result[FutureDaily], error) {
	var out model.Result[FutureDaily]
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if _, err := q.describe(); err != nil {
		return out, err
	}
	out.Meta = q.meta(b.source)
	key := reportKey{FutureDay: q.FutureDay}
	s, err := b.selectSheet(key, q.AsOf)
	problem := func(object string, row, column int, err error) {
		reportFailure(&out, key, s.Version, object, row, column, err)
	}
	if err != nil {
		problem("future.daily", 0, 0, err)
		return finish(out)
	}
	if s.Excerpt {
		problem("future.daily.excerpt", 0, 0, ErrReportExcerpt)
	}
	if s.err != nil {
		problem("future.daily.file", 0, 0, s.err)
		if len(s.rows) == 0 {
			return finish(out)
		}
	}
	var wanted Specification
	if q.Code != "" {
		wanted, err = q.resolve(ctx, b.catalog, q.Code, q.Month, q.AsOf)
		if err != nil {
			problem("future.contract", 0, 0, err)
			return finish(out)
		}
	}
	seen := make(map[Key]table.Row)
	conflict := make(map[Key]bool)
	var quotes []FutureDaily
	for _, row := range s.rows {
		if err := ctx.Err(); err != nil {
			return model.Result[FutureDaily]{}, err
		}
		cell := row.Cells[0]
		code := s.contractCode(cell.Text)
		if q.Code != "" && code != wanted.ID.Code && !slices.Contains(wanted.Aliases, code) {
			continue
		}
		spec, err := q.resolve(ctx, b.catalog, code, "", q.AsOf)
		if err == nil && (s.Venue == model.VenueSHFE || s.Venue == model.VenueINE) && cell.Text != spec.Month[2:4]+spec.Month[5:] {
			err = model.ErrCodeNotFound
		}
		if err != nil {
			problem("future.contract", row.Number, cell.Column, err)
			continue
		}
		if q.Month != "" && spec.Month != q.Month {
			continue
		}
		if prev, exists := seen[spec.Key]; exists {
			if !slices.Equal(prev.Cells, row.Cells) && !conflict[spec.Key] {
				conflict[spec.Key] = true
				problem("future.daily", row.Number, cell.Column, &ContractError{Key: spec.Key, Date: q.Date, Err: model.ErrVersionConflict})
			}
			continue
		}
		seen[spec.Key] = row
		quote, col, err := s.prices(row, spec)
		if err != nil {
			problem("future.daily", row.Number, col, &ContractError{Key: spec.Key, Date: q.Date, Err: err})
			continue
		}
		quotes = append(quotes, quote)
	}
	for _, quote := range quotes {
		if conflict[quote.Spec.Key] {
			continue
		}
		if quote.Settlement == nil {
			problem("future.settlement", quote.Row, seen[quote.Spec.Key].Cells[6].Column, &ContractError{Key: quote.Spec.Key, Date: q.Date, Err: ErrSettlementMissing})
		}
		if quote.VolumeBasis == "" && (quote.Volume.Number != nil || quote.Amount.Number != nil) ||
			quote.PositionBasis == "" && (quote.OpenInterest.Number != nil || quote.InterestChange.Number != nil) {
			problem("future.counting", quote.Row, 0, &ContractError{Key: quote.Spec.Key, Date: q.Date, Err: ErrCountingMissing})
		}
		out.Records = append(out.Records, model.Record[FutureDaily]{Value: quote})
	}
	if len(out.Records) == 0 && len(out.Failures) == 0 {
		problem("future.daily", 0, 0, model.ErrNotCovered)
	}
	return finish(out)
}
