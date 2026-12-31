package tickflow

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// field 是客户端契约中的列名，不含未受信任的键或值。
type columnError struct {
	field string
	cause error
}

func (e *columnError) Error() string { return "tickflow: invalid " + e.field + " column" }
func (e *columnError) Unwrap() error { return e.cause }

func responseObject(err error) string {
	var e *columnError
	if errors.As(err, &e) {
		return "response." + e.field
	}
	return "response"
}

// 七个数组以位置关联。身份或列结构出错时整批无效，不能把后续数值配给错误日期。
type columns struct {
	Timestamp, Open, High, Low, Close, Volume, Amount []json.RawMessage
}

func readColumns(resp guanchao.HTTPResponse, symbol string, count int, asset model.AssetClass) (columns, error) {
	return readBatchColumns(resp, symbol, count, asset, "")
}

func readBatchColumns(resp guanchao.HTTPResponse, symbol string, count int, asset model.AssetClass, period string) (columns, error) {
	contentType, params, err := mime.ParseMediaType(resp.ContentType)
	if resp.StatusCode != http.StatusOK || err != nil || contentType != "application/json" ||
		params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8") {
		return columns{}, model.ErrProtocol
	}
	var payload struct {
		Data map[string]map[string]json.RawMessage `json:"data"`
	}
	if !utf8.Valid(resp.Body) || !json.Valid(resp.Body) {
		return columns{}, model.ErrParse
	}
	if strictjson.Decode(resp.Body, &payload) != nil || payload.Data == nil || len(payload.Data) > 1 {
		return columns{}, model.ErrProtocol
	}
	// 休市日实报空对象，不含请求证券。只有带正确证券键的七个空列才是可核的空集。
	if len(payload.Data) == 0 {
		return columns{}, model.ErrNotCovered
	}
	fields := payload.Data[symbol]
	if fields == nil {
		return columns{}, &columnError{"symbol", model.ErrProtocol}
	}
	if period != "" {
		for k, want := range map[string]string{"period": period, "symbol": symbol} {
			if v := fields[k]; v != nil {
				var got string
				if json.Unmarshal(v, &got) != nil || got != want {
					return columns{}, &columnError{k, model.ErrProtocol}
				}
			}
		}
	}
	if fields["adjust"] != nil && string(fields["adjust"]) != `"none"` {
		return columns{}, &columnError{"adjust", model.ErrProtocol}
	}
	// 当前版本没有协商单位覆盖的协议。新增非空单位声明时先暂停该批，
	// 不能把新口径的量额按既定的手、元等单位返回。
	for _, key := range []string{"volume_unit", "amount_unit", "price_unit"} {
		if v := fields[key]; v != nil && string(v) != "null" {
			return columns{}, &columnError{key, model.ErrProtocol}
		}
	}
	return unpackColumns(fields, count, asset)
}

func unpackColumns(fields map[string]json.RawMessage, count int, asset model.AssetClass) (columns, error) {
	var col columns
	for _, f := range []struct {
		name   string
		values *[]json.RawMessage
	}{
		{"timestamp", &col.Timestamp},
		{"open", &col.Open}, {"high", &col.High},
		{"low", &col.Low}, {"close", &col.Close},
		{"volume", &col.Volume}, {"amount", &col.Amount},
	} {
		// 指数可只披露收盘。整列缺报时保留空值，列已出现就必须与时间戳等长。
		if asset == model.AssetIndex && f.name != "timestamp" && fields[f.name] == nil {
			*f.values = make([]json.RawMessage, len(col.Timestamp))
			continue
		}
		if json.Unmarshal(fields[f.name], f.values) != nil || *f.values == nil || len(*f.values) != len(col.Timestamp) {
			return columns{}, &columnError{f.name, model.ErrProtocol}
		}
	}
	if len(col.Timestamp) > count {
		return columns{}, model.NewError(model.ErrProtocol, stock.ErrSourceLimit)
	}
	return col, nil
}

func (p provider) day(raw json.RawMessage, dates model.DateRange) (model.Date, error) {
	ms, err := strconv.ParseInt(string(raw), 10, 64)
	if err != nil {
		return "", model.NewError(model.ErrProtocol, model.ErrInvalidTime)
	}
	at := time.UnixMilli(ms).In(p.location)
	date := model.Date(at.Format(time.DateOnly))
	if at.Hour() != 0 || at.Minute() != 0 || at.Second() != 0 || at.Nanosecond() != 0 || date.Validate() != nil || !dates.Contains(date) {
		return "", model.NewError(model.ErrProtocol, stock.ErrBarAlignment)
	}
	return date, nil
}

func (p provider) decode(ctx context.Context, resp guanchao.HTTPResponse, id model.InstrumentID, symbol string, count int, period stock.Period, out *model.Result[stock.DailyInput]) error {
	col, err := readColumns(resp, symbol, count, id.Asset)
	if err != nil {
		return err
	}
	// 按原始行数判定上限，不能因坏行被排除而把触顶误认为短页。
	if len(col.Timestamp) == count {
		cause := model.NewError(model.ErrNotCovered, errors.Join(stock.ErrSourceLimit, guanchao.ErrTruncated))
		out.Failures = append(out.Failures, failure(id, *out.Meta.Coverage.Dates, "source_limit", cause))
	}
	for i, raw := range col.Timestamp {
		if err := ctx.Err(); err != nil {
			return err
		}
		date, err := p.day(raw, *out.Meta.Coverage.Dates)
		if err != nil {
			return &columnError{"timestamp", err}
		}
		v, field, err := col.row(i, id, date, p.beijing)
		if err != nil {
			// 已收到该交易日的坏行，不能误报为上游完全缺日。
			if period == stock.Day {
				err = model.NewError(model.ErrData, errors.Join(stock.ErrInvalidDailyRow, err))
			}
			out.Failures = append(out.Failures, failure(id, model.DateRange{Start: date, End: date}, field, err))
			continue
		}
		out.Records = append(out.Records, model.Record[stock.DailyInput]{Value: v})
	}
	return nil
}

func (col columns) row(i int, id model.InstrumentID, date model.Date, bj *BeijingSeries) (stock.DailyInput, string, error) {
	v := stock.DailyInput{ID: id, Date: date, Basis: stock.Unadjusted, Status: stock.Provisional, Version: Version}
	quantity, amount, shares := model.UnitLot, model.UnitCurrency, int64(100)
	if bj != nil {
		quantity, amount, shares = bj.VolumeUnit, bj.AmountUnit, bj.SharesPerLot
		if bj.UnitReference != "" {
			v.Version += ".bj." + bj.UnitReference
		}
	}
	if quantity == model.UnitLot {
		v.Lot = &model.QuantitySpec{Per: model.UnitLot, Unit: model.UnitShare, Multiplier: model.DecimalFromInt(shares)}
	}
	for _, f := range []struct {
		name   string
		raw    json.RawMessage
		target *model.Value
	}{
		{"open", col.Open[i], &v.Open}, {"high", col.High[i], &v.High},
		{"low", col.Low[i], &v.Low}, {"close", col.Close[i], &v.Close},
		{"volume", col.Volume[i], &v.Volume}, {"amount", col.Amount[i], &v.Amount},
	} {
		// 原始 JSON 数字直接转十进制。科学计数法只移动小数点，不经浮点。
		n, err := (table.Cell{Raw: string(f.raw)}).Decimal()
		if err != nil {
			return v, f.name, model.NewError(model.ErrData, err)
		}
		switch f.name {
		case "volume":
			*f.target = model.Value{Number: &n, Unit: quantity}
		case "amount":
			*f.target = model.Value{Number: &n, Unit: amount, Currency: model.CurrencyCNY}
		default:
			*f.target = model.Value{Number: &n, Unit: model.UnitCurrency, Currency: model.CurrencyCNY}
		}
	}
	// 未知单位的原数仅在包内传递给 BeijingBarsEndpoint，不能进入标准查询。
	if quantity == "" {
		if v.Volume.Number.Sign() < 0 || v.Amount.Number.Sign() < 0 {
			return v, "turnover", model.ErrInvalidValue
		}
		if v.Low.Number.Sign() <= 0 || v.Low.Number.Cmp(*v.Open.Number) > 0 || v.Low.Number.Cmp(*v.Close.Number) > 0 ||
			v.High.Number.Cmp(*v.Open.Number) < 0 || v.High.Number.Cmp(*v.Close.Number) < 0 {
			return v, "price", model.ErrInvalidValue
		}
		return v, "", nil
	}
	if _, err := stock.NormalizeDaily(v); err != nil {
		var field *stock.FieldError
		if errors.As(err, &field) {
			return v, field.Field, err
		}
		return v, "record", err
	}
	return v, "", nil
}
