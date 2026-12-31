// Package minutecsv 把调用方有权使用的单只沪深北股票分钟 CSV 映射为 stock.BarSeries。
// 仅读取本地输入，不下载行情。交易日历、场次、缺口和冲突由 stock.QueryBars 核对。
package minutecsv

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// Layout 指明表头或固定列序。格式相同不表示数据来自同一供应商。
type Layout string

const (
	// Chinese 按时间、开盘、最高、最低、收盘、成交量、成交额列名取值。
	Chinese Layout = "zh"
	// English 按 day、open、high、low、close、volume、amount 列名取值。
	English Layout = "en"
	// Split 为无表头的日期、时刻、开、高、低、收、量、额八列。
	Split Layout = "split"
)

// Options 描述一份已独立确认标的、历史范围及统一口径的文件。
// 时间为上海当地钟面时间，价格为每股货币主单位。成交量为手时必须给出每手股数。
type Options struct {
	Layout       Layout
	Encoding     table.Encoding
	ID           model.InstrumentID
	Dates        model.DateRange
	Period       stock.Period
	Label        stock.Label
	Basis        stock.PriceBasis
	Status       stock.BarStatus
	Currency     model.Currency
	VolumeUnit   model.Unit
	SharesPerLot int64
	AmountUnit   model.Unit
	Version      string
}

// Result 成功时 Series.Rows 与 Table.Rows 按输入顺序一一对应。
// 附加列留在 Table 中，不参与合成。读取成功只表示文件可解析，不保证交易时段完整。
type Result struct {
	Series stock.BarSeries
	Table  table.Result
}

// Read 从当前游标读到末尾，不关闭 r。出错时不返回可查询的 Series。
// Table 保留已解码的原表供定位问题，ErrPartial 仅指表格层读到部分完整行。
func Read(r io.Reader, o Options) (Result, error) {
	if err := o.validate(); err != nil {
		return Result{}, err
	}
	read := table.Read
	if o.Layout == Split {
		read = table.ReadRows
	}
	raw, err := read(r, table.Options{Format: table.CSV, Encoding: o.Encoding})
	out := Result{Table: raw}
	if err != nil {
		return out, err
	}
	cols, err := columns(o.Layout, raw.Header)
	if err != nil {
		return out, err
	}
	if len(raw.Rows) == 0 {
		return out, model.NewError(model.ErrData, stock.ErrBarGap)
	}
	zone, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return out, err
	}
	series := stock.BarSeries{ID: o.ID, Period: o.Period, Dates: o.Dates, Rows: make([]stock.BarInput, len(raw.Rows))}
	for i, row := range raw.Rows {
		bar, err := o.parse(row.Cells, cols, zone)
		if err != nil {
			return out, fmt.Errorf("minute csv row %d: %w", row.Number, err)
		}
		series.Rows[i] = bar
	}
	out.Series = series
	return out, nil
}

func (o Options) validate() error {
	if o.ID.Validate() != nil || o.ID.Market != model.MarketCN || o.ID.Asset != model.AssetStock ||
		o.ID.Venue != model.VenueXSHG && o.ID.Venue != model.VenueXSHE && o.ID.Venue != model.VenueBJSE ||
		o.Dates.Validate() != nil || o.Currency.Validate() != nil ||
		o.Label != stock.StartLabel && o.Label != stock.EndLabel ||
		o.Status != stock.Final && o.Status != stock.Provisional {
		return model.ErrInvalidRequest
	}
	if o.Basis != stock.Unadjusted {
		return model.NewError(model.ErrUnsupported, stock.ErrPriceBasis)
	}
	if o.Layout != Split && o.Layout != Chinese && o.Layout != English {
		return model.ErrUnsupported
	}
	switch o.Period {
	case stock.Minute1, stock.Minute5, stock.Minute15, stock.Minute30, stock.Minute60:
	default:
		return model.ErrUnsupported
	}
	if o.VolumeUnit == model.UnitLot {
		if o.SharesPerLot <= 0 {
			return model.NewError(model.ErrInvalidRequest, model.ErrMissingMultiplier)
		}
	} else if o.VolumeUnit != model.UnitShare || o.SharesPerLot != 0 {
		return model.NewError(model.ErrInvalidRequest, model.ErrUnitMismatch)
	}
	amount := model.Value{Unit: o.AmountUnit, Currency: o.Currency, Missing: model.MissingEmpty}
	if err := amount.Validate(); err != nil {
		return model.NewError(model.ErrInvalidRequest, err)
	}
	return nil
}

// 只接收明确识别的单标的结构，不能把带证券代码、周期或复权列的混合表作为一种口径读取。
func columns(layout Layout, header []string) ([7]int, error) {
	if layout == Split {
		return [7]int{1, 2, 3, 4, 5, 6, 7}, nil
	}
	names := []string{"day", "open", "high", "low", "close", "volume", "amount"}
	var extra []string
	if layout == Chinese {
		names = []string{"时间", "开盘", "最高", "最低", "收盘", "成交量", "成交额"}
		extra = []string{"均价", "涨跌幅", "涨跌额", "振幅", "换手率"}
	}
	var cols [7]int
	for i, name := range names {
		cols[i] = slices.Index(header, name)
		if cols[i] < 0 {
			return cols, model.NewError(model.ErrParse, table.ErrHeader)
		}
	}
	for _, h := range header {
		if !slices.Contains(names, h) && !slices.Contains(extra, h) {
			return cols, model.NewError(model.ErrParse, table.ErrHeader)
		}
	}
	return cols, nil
}

func (o Options) parse(cells []table.Cell, cols [7]int, zone *time.Location) (stock.BarInput, error) {
	if o.Layout == Split && len(cells) != 8 {
		return stock.BarInput{}, model.NewError(model.ErrParse, table.ErrWidth)
	}
	stamp := cells[cols[0]].Raw
	if o.Layout == Split {
		stamp = cells[0].Raw + " " + stamp
	}
	if len(stamp) == len("2006-01-02 15:04") {
		stamp += ":00"
	}
	t, err := time.ParseInLocation(time.DateTime, stamp, zone)
	if err != nil || t.Second() != 0 || t.Format(time.DateTime) != stamp {
		return stock.BarInput{}, model.NewError(model.ErrParse, model.ErrInvalidTime)
	}
	at, err := model.ParseInstant(t.Format(time.RFC3339))
	if err != nil {
		return stock.BarInput{}, model.NewError(model.ErrParse, err)
	}
	day := model.Date(t.Format(time.DateOnly))
	if !o.Dates.Contains(day) {
		return stock.BarInput{}, model.NewError(model.ErrData, stock.ErrBarAlignment)
	}
	in := stock.DailyInput{ID: o.ID, Date: day, Basis: o.Basis, Status: o.Status, Version: o.Version}
	if o.VolumeUnit == model.UnitLot {
		in.Lot = &model.QuantitySpec{Per: model.UnitLot, Unit: model.UnitShare, Multiplier: model.DecimalFromInt(o.SharesPerLot)}
	}
	for i, f := range []struct {
		dst      *model.Value
		unit     model.Unit
		currency model.Currency
	}{
		{&in.Open, model.UnitCurrency, o.Currency},
		{&in.High, model.UnitCurrency, o.Currency},
		{&in.Low, model.UnitCurrency, o.Currency},
		{&in.Close, model.UnitCurrency, o.Currency},
		{&in.Volume, o.VolumeUnit, ""},
		{&in.Amount, o.AmountUnit, o.Currency},
	} {
		cell := cells[cols[i+1]]
		*f.dst, err = model.ParseValue(cell.Raw, f.unit, f.currency)
		if err != nil {
			return stock.BarInput{}, fmt.Errorf("column %d: %w", cell.Column, model.NewError(model.ErrParse, err))
		}
	}
	if _, err := stock.NormalizeDaily(in); err != nil {
		var field *stock.FieldError
		if errors.As(err, &field) {
			return stock.BarInput{}, fmt.Errorf("%s: %w", field.Field, err)
		}
		return stock.BarInput{}, err
	}
	return stock.BarInput{DailyInput: in, Period: o.Period, Label: o.Label, At: &at}, nil
}
