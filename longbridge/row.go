package longbridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/stock"
)

// 按精确键名分离数据与状态，重复键一律拒绝。不能向调用方透出 JSON 错误中的响应片段。
func object(b []byte) (map[string]json.RawMessage, error) {
	if !utf8.Valid(b) {
		return nil, model.ErrParse
	}
	d := json.NewDecoder(bytes.NewReader(b))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return nil, model.ErrParse
	}
	out := make(map[string]json.RawMessage)
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || out[name] != nil {
			return nil, model.ErrProtocol
		}
		var value json.RawMessage
		if d.Decode(&value) != nil {
			return nil, model.ErrParse
		}
		out[name] = value
	}
	if tok, err := d.Token(); err != nil || tok != json.Delim('}') || len(bytes.TrimSpace(b[d.InputOffset():])) != 0 {
		return nil, model.ErrParse
	}
	return out, nil
}

func checkEcho(fields map[string]json.RawMessage) (string, error) {
	// REST 未要求回显每个请求参数。若有回显，就不能接受相反的标记。
	if v := fields["adjust_type"]; v != nil && string(v) != "0" {
		return "adjust_type", model.NewError(model.ErrProtocol, stock.ErrPriceBasis)
	}
	if v := fields["period"]; v != nil && string(v) != "1000" {
		return "period", model.ErrProtocol
	}
	if v := fields["trade_session"]; v != nil && string(v) != "0" {
		return "trade_session", model.ErrProtocol
	}
	return "", nil
}

func parseRow(raw []byte, s Specification, window model.DateRange) (stock.DailyInput, Observation, string, error) {
	var in stock.DailyInput
	obs := Observation{ID: s.ID}
	fields, err := object(raw)
	if err != nil {
		return in, obs, "candlestick", err
	}
	if json.Unmarshal(fields["timestamp"], &obs.Timestamp) != nil || !digits.MatchString(obs.Timestamp) {
		return in, obs, "timestamp", model.ErrProtocol
	}
	sec, err := strconv.ParseInt(obs.Timestamp, 10, 64)
	if err != nil || sec > 253402300799 {
		return in, obs, "timestamp", model.ErrData
	}
	date, err := model.DateAt(time.Unix(sec, 0), zone)
	if err != nil || !window.Contains(date) {
		return in, obs, "timestamp", model.ErrProtocol
	}
	obs.Date = date
	if key, err := checkEcho(fields); err != nil {
		return in, obs, key, err
	}
	if value, ok := fields["symbol"]; ok {
		var actual string
		if json.Unmarshal(value, &actual) != nil || actual != symbol(s.ID) {
			return in, obs, "symbol", model.ErrProtocol
		}
	}
	in = stock.DailyInput{ID: s.ID, Date: date, Basis: stock.Unadjusted, Status: stock.Final, Version: versionPrefix + s.Evidence}
	if s.VolumeUnit == model.UnitLot {
		in.Lot = &model.QuantitySpec{Per: model.UnitLot, Unit: model.UnitShare, Multiplier: model.DecimalFromInt(s.SharesPerLot)}
	}
	for _, f := range []struct {
		key      string
		original *string
		dst      *model.Value
		unit     model.Unit
	}{
		{"open", &obs.Open, &in.Open, s.PriceUnit},
		{"high", &obs.High, &in.High, s.PriceUnit},
		{"low", &obs.Low, &in.Low, s.PriceUnit},
		{"close", &obs.Close, &in.Close, s.PriceUnit},
		{"volume", &obs.Volume, &in.Volume, s.VolumeUnit},
		{"turnover", &obs.Turnover, &in.Amount, s.AmountUnit},
	} {
		if json.Unmarshal(fields[f.key], f.original) != nil || *f.original == "" {
			return in, obs, f.key, model.ErrProtocol
		}
		currency := s.Currency
		if f.key == "volume" {
			if !digits.MatchString(*f.original) {
				return in, obs, f.key, model.ErrData
			}
			if _, err := strconv.ParseInt(*f.original, 10, 64); err != nil {
				return in, obs, f.key, model.ErrData
			}
			currency = ""
		}
		n, err := model.ParseDecimal(*f.original)
		if err != nil {
			return in, obs, f.key, model.ErrData
		}
		*f.dst = model.Value{Number: &n, Unit: f.unit, Currency: currency}
	}
	if _, err := stock.NormalizeDaily(in); err != nil {
		var field *stock.FieldError
		if errors.As(err, &field) {
			return in, obs, field.Field, err
		}
		return in, obs, "daily", err
	}
	return in, obs, "", nil
}
