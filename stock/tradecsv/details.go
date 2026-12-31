package tradecsv

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// DetailOptions 指定一份已确认的单证券、单日成交明细。ID、Day、Version 由调用方提供。
// 价以每股货币主单位表示。只为文件中存在的量额列指定单位，手数列已明确为手。
// Grain 留空表示粒度未知，不从笔数、时间差或列名推定。
type DetailOptions struct {
	ID         model.InstrumentID
	Day        model.Date
	Version    string
	Encoding   table.Encoding
	Currency   model.Currency
	VolumeUnit model.Unit
	AmountUnit model.Unit
	Grain      stock.TradeGrain
}

// Details 保留原列序及原行序。每行 Fields 以原表头为键，值为解码后的单元格原文。
// 查键可区分缺列和空格，数值列另由 model.Value.Missing 区分空值和实报零。
type Details struct {
	Header []string
	Rows   []stock.TradeDetail
}

// ReadDetails 读取来源实际提供的明细，不要求序号或独立汇总，不排序、去重或换算。
// 时间接受 RFC 3339、上海当地 YYYY-MM-DD HH:MM:SS 或 HH:MM:SS，可带小数秒。
// “最新价”和“最新”只表示该行报告的价格。其他原始列（如价格变动、区间结束和五档）留在 Fields。
// 调用方须确认输入为来源明细。读取成功不证明全天覆盖或逐笔身份。出错不返回前缀。
func ReadDetails(r io.Reader, o DetailOptions) (Details, error) {
	raw, err := table.Read(r, table.Options{Format: table.CSV, Encoding: o.Encoding})
	if err != nil {
		return Details{}, err
	}
	columns, err := detailColumns(raw.Header)
	if err != nil {
		return Details{}, err
	}
	if len(raw.Rows) == 0 {
		return Details{}, model.NewError(model.ErrData, stock.ErrEventGap)
	}
	if err := o.bindUnits(columns); err != nil {
		return Details{}, model.NewError(model.ErrInvalidRequest, err)
	}
	zone, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return Details{}, err
	}
	out := Details{Header: raw.Header, Rows: make([]stock.TradeDetail, len(raw.Rows))}
	for i, row := range raw.Rows {
		fields := make(map[string]string, len(raw.Header))
		for j, name := range raw.Header {
			fields[name] = row.Cells[j].Raw
		}
		out.Rows[i], err = o.detail(fields, columns, zone)
		if err != nil {
			return Details{}, fmt.Errorf("trade details row %d: %w", row.Number, err)
		}
	}
	return out, nil
}

// 同一语义出现两列时不替用户选取。额外列不参与映射，仍逐格保留。
func detailColumns(header []string) (map[string]string, error) {
	columns := make(map[string]string)
	for _, name := range header {
		key := name
		switch name {
		case "时间", "成交时间", "ticktime":
			key = "时间"
		case "成交价", "成交价格", "最新价", "最新", "price":
			key = "成交价"
		case "成交量", "手数", "volume":
			key = "成交量"
		case "成交额", "成交金额":
			key = "成交额"
		case "成交笔数", "合并笔数":
			key = "成交笔数"
		case "方向", "买卖盘性质", "性质":
			key = "方向"
		}
		if columns[key] != "" {
			return nil, model.NewError(model.ErrParse, table.ErrHeader)
		}
		columns[key] = name
	}
	if columns["时间"] == "" {
		return nil, model.NewError(model.ErrParse, table.ErrHeader)
	}
	if columns["时间"] == "ticktime" && columns["方向"] == "" {
		columns["方向"] = columns["kind"]
	}
	if columns["成交价"] != "" || columns["方向"] != "" {
		return columns, nil
	}
	// 量额、笔数或序号可以单独披露，附带这些统计的 K 线仍不能作为明细。
	has := func(names ...string) bool {
		for _, name := range names {
			if columns[name] != "" {
				return true
			}
		}
		return false
	}
	bar := has("开盘", "开盘价", "open") && has("最高", "最高价", "high") &&
		has("最低", "最低价", "low") && has("收盘", "收盘价", "close")
	if bar || !has("成交量", "成交额", "成交笔数", "源序号") {
		return nil, model.NewError(model.ErrParse, table.ErrHeader)
	}
	return columns, nil
}

func (o *DetailOptions) bindUnits(columns map[string]string) error {
	if columns["成交量"] == "手数" {
		if o.VolumeUnit != "" && o.VolumeUnit != model.UnitLot {
			return model.ErrUnitMismatch
		}
		o.VolumeUnit = model.UnitLot
	} else if columns["成交量"] != "" {
		switch o.VolumeUnit {
		case model.UnitLot, model.UnitShare, model.UnitTenThousandShares:
		case "":
			return model.ErrInvalidUnit
		default:
			return model.ErrUnitMismatch
		}
	}
	if columns["成交价"] != "" || columns["成交额"] != "" {
		if err := o.Currency.Validate(); err != nil {
			return err
		}
	}
	if columns["成交额"] != "" {
		amount := model.Value{Unit: o.AmountUnit, Currency: o.Currency, Missing: model.MissingEmpty}
		return amount.Validate()
	}
	return nil
}

func (o DetailOptions) detail(fields, columns map[string]string, zone *time.Location) (stock.TradeDetail, error) {
	for _, name := range []string{"交易所", "市场代码"} {
		if v := strings.TrimSpace(fields[name]); v != "" && detailVenue(v) != o.ID.Venue {
			return stock.TradeDetail{}, model.NewError(model.ErrData, model.ErrInvalidInstrumentID)
		}
	}
	if code := strings.TrimSpace(fields["证券代码"]); code != "" && code != o.ID.Code {
		return stock.TradeDetail{}, model.NewError(model.ErrData, model.ErrInvalidInstrumentID)
	}
	if symbol := strings.TrimSpace(fields["symbol"]); symbol != "" && !matchesSymbol(symbol, o.ID) {
		return stock.TradeDetail{}, model.NewError(model.ErrData, model.ErrInvalidInstrumentID)
	}
	for _, name := range []string{"日期", "交易日", "交易日期", "成交日期"} {
		if d := strings.TrimSpace(fields[name]); d != "" && model.Date(d) != o.Day {
			return stock.TradeDetail{}, model.NewError(model.ErrData, model.ErrInvalidTime)
		}
	}
	at, err := detailTime(strings.TrimSpace(fields[columns["时间"]]), o.Day, zone)
	if err != nil {
		return stock.TradeDetail{}, model.NewError(model.ErrParse, err)
	}
	v := stock.TradeDetail{
		ID: o.ID, Day: o.Day, Version: o.Version, Grain: o.Grain, At: at, Fields: fields,
		RawDirection: fields[columns["方向"]], Direction: stock.DirectionUnknown,
	}
	// 只有显式使用 SDK 方向枚举的来源可直接解释。保留其他字母或买卖盘标签。
	if columns["方向"] == "方向" {
		switch d := stock.Direction(strings.TrimSpace(v.RawDirection)); d {
		case stock.BuyerInitiated, stock.SellerInitiated, stock.Uptick, stock.Downtick, stock.Neutral:
			v.Direction = d
		}
	}
	for _, f := range []struct {
		key string
		dst **uint64
	}{
		{"源序号", &v.Sequence},
		{"成交笔数", &v.Count},
	} {
		s := strings.TrimSpace(fields[columns[f.key]])
		if s == "" {
			continue
		}
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return stock.TradeDetail{}, fmt.Errorf("%s: %w", f.key, model.NewError(model.ErrParse, model.ErrInvalidValue))
		}
		*f.dst = &n
	}
	for _, f := range []struct {
		key      string
		dst      **model.Value
		unit     model.Unit
		currency model.Currency
	}{
		{"成交价", &v.Price, model.UnitCurrency, o.Currency},
		{"成交量", &v.Volume, o.VolumeUnit, ""},
		{"成交额", &v.Amount, o.AmountUnit, o.Currency},
	} {
		if name := columns[f.key]; name != "" {
			value, err := model.ParseValue(fields[name], f.unit, f.currency)
			if err != nil {
				return stock.TradeDetail{}, fmt.Errorf("%s: %w", f.key, model.NewError(model.ErrParse, err))
			}
			*f.dst = &value
		}
	}
	if err := v.Validate(); err != nil {
		return stock.TradeDetail{}, model.NewError(model.ErrData, err)
	}
	return v, nil
}

func matchesSymbol(symbol string, id model.InstrumentID) bool {
	if len(symbol) == 6 && strings.Trim(symbol, "0123456789") == "" {
		return symbol == id.Code
	}
	return len(symbol) > 2 && detailVenue(symbol[:2]) == id.Venue && symbol[2:] == id.Code
}

func detailVenue(s string) model.Venue {
	switch strings.ToUpper(s) {
	case "SH":
		return model.VenueXSHG
	case "SZ":
		return model.VenueXSHE
	case "BJ":
		return model.VenueBJSE
	}
	return model.Venue(s)
}

func detailTime(s string, day model.Date, zone *time.Location) (model.Instant, error) {
	if strings.Contains(s, "T") {
		return model.ParseInstant(s)
	}
	if !strings.Contains(s, " ") {
		s = string(day) + " " + s
	}
	local, err := time.ParseInLocation(time.DateTime, s, zone)
	if err != nil {
		return model.Instant{}, model.ErrInvalidTime
	}
	// 从原文拼接，避免格式化时去掉小数尾零或截断纳秒以后的数字。
	return model.ParseInstant(strings.Replace(s, " ", "T", 1) + local.Format("-07:00"))
}
