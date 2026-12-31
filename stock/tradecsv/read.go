// Package tradecsv 读取调用方有权处理的成交明细 CSV。ReadDetails 按源字段返回，
// Read 要求来源序号和明确的合并口径。不下载行情，不从行号、相邻记录或报价补字段。
package tradecsv

import (
	"fmt"
	"io"
	"strconv"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// Options 描述同一证券、交易日、序号空间和合并口径的文件。
// Series.Window 和 Grain 须按独立依据指定。成交价用每股货币主单位。
type Options struct {
	Source       string
	Series       stock.EventSeries
	Grain        stock.TradeGrain
	Basis        stock.PriceBasis
	Encoding     table.Encoding
	Currency     model.Currency
	VolumeUnit   model.Unit
	SharesPerLot int64
	AmountUnit   model.Unit
}

// Read 从当前游标读到末尾，不关闭 r。保留源序号和原顺序，不返回残缺文件的前缀。
// 成功后将来源注册到客户端，用 stock.QueryTrades 检查重放、冲突和完整性。
func Read(r io.Reader, o Options) (*stock.EventSource[stock.TradeRequest, stock.TradeInput], error) {
	if o.Basis != stock.Unadjusted {
		return nil, model.NewError(model.ErrUnsupported, stock.ErrPriceBasis)
	}
	if o.Grain.Kind != stock.TimeSlice && o.Grain.Kind != stock.Grouped {
		return nil, model.NewError(model.ErrUnsupported, stock.ErrTradeGrain)
	}
	var lot *model.QuantitySpec
	if o.VolumeUnit == model.UnitLot {
		if o.SharesPerLot <= 0 {
			return nil, model.NewError(model.ErrInvalidRequest, model.ErrMissingMultiplier)
		}
		lot = &model.QuantitySpec{Per: model.UnitLot, Unit: model.UnitShare, Multiplier: model.DecimalFromInt(o.SharesPerLot)}
	} else if (o.VolumeUnit != model.UnitShare && o.VolumeUnit != model.UnitTenThousandShares) || o.SharesPerLot != 0 {
		return nil, model.NewError(model.ErrInvalidRequest, model.ErrUnitMismatch)
	}
	raw, err := table.Read(r, table.Options{Format: table.CSV, Encoding: o.Encoding})
	if err != nil {
		return nil, err
	}
	columns := make(map[string]int, len(raw.Header))
	for i, name := range raw.Header {
		switch name {
		case "交易所", "证券代码", "源序号", "时间", "成交价", "成交量", "成交额", "方向", "合并笔数", "区间结束":
			columns[name] = i
		default:
			return nil, model.NewError(model.ErrParse, table.ErrHeader)
		}
	}
	for _, name := range []string{"交易所", "证券代码", "源序号", "时间", "成交价", "成交量"} {
		if _, ok := columns[name]; !ok {
			return nil, fmt.Errorf("trade csv %s: %w", name, model.NewError(model.ErrParse, table.ErrHeader))
		}
	}
	if len(raw.Rows) == 0 {
		return nil, model.NewError(model.ErrData, stock.ErrEventGap)
	}
	rows := make([]stock.TradeInput, len(raw.Rows))
	for i, row := range raw.Rows {
		rows[i], err = o.parse(row, columns)
		if err != nil {
			return nil, fmt.Errorf("trade csv row %d: %w", row.Number, err)
		}
		rows[i].Lot = lot
	}
	return stock.NewTradeSource(o.Source, o.Series, o.Grain, rows)
}

func (o Options) parse(row table.Row, columns map[string]int) (stock.TradeInput, error) {
	get := func(name string) string {
		if i, ok := columns[name]; ok {
			return row.Cells[i].Raw
		}
		return ""
	}
	w := o.Series.Window
	if get("交易所") != string(w.ID.Venue) || get("证券代码") != w.ID.Code {
		return stock.TradeInput{}, model.NewError(model.ErrData, model.ErrInvalidInstrumentID)
	}
	seq, err := strconv.ParseUint(get("源序号"), 10, 64)
	if err != nil || seq == 0 {
		return stock.TradeInput{}, fmt.Errorf("sequence: %w", model.NewError(model.ErrParse, model.ErrInvalidValue))
	}
	at, err := model.ParseInstant(get("时间"))
	if err != nil {
		return stock.TradeInput{}, model.NewError(model.ErrParse, err)
	}
	if end := get("区间结束"); end != "" {
		until, err := model.ParseInstant(end)
		if err != nil || o.Grain.Kind != stock.TimeSlice || !until.Time().Equal(at.Time().Add(o.Grain.Interval)) {
			return stock.TradeInput{}, model.NewError(model.ErrData, stock.ErrSliceBoundary)
		}
	}
	in := stock.TradeInput{
		Event: stock.Event{ID: w.ID, Day: w.Day, Version: w.Version, At: at, Sequence: seq, Basis: o.Basis},
		Grain: o.Grain, Direction: stock.Direction(get("方向")),
	}
	if count := get("合并笔数"); count != "" {
		in.Count, err = strconv.ParseUint(count, 10, 64)
		if err != nil || in.Count == 0 {
			return stock.TradeInput{}, model.NewError(model.ErrParse, stock.ErrTradeGrain)
		}
	}
	if in.Grain.Kind == stock.Grouped && in.Count < 2 {
		return stock.TradeInput{}, model.NewError(model.ErrData, stock.ErrTradeGrain)
	}
	in.Price, err = model.ParseValue(get("成交价"), model.UnitCurrency, o.Currency)
	if err != nil {
		return stock.TradeInput{}, fmt.Errorf("price: %w", model.NewError(model.ErrParse, err))
	}
	in.Volume, err = model.ParseValue(get("成交量"), o.VolumeUnit, "")
	if err != nil {
		return stock.TradeInput{}, fmt.Errorf("volume: %w", model.NewError(model.ErrParse, err))
	}
	if _, ok := columns["成交额"]; ok {
		amount, err := model.ParseValue(get("成交额"), o.AmountUnit, o.Currency)
		if err != nil {
			return stock.TradeInput{}, fmt.Errorf("amount: %w", model.NewError(model.ErrParse, err))
		}
		in.Amount = &amount
	}
	return in, nil
}
