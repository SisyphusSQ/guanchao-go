package reconcile

import (
	"errors"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/longbridge"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

var names = [...]string{"open", "high", "low", "close", "volume", "amount"}

func values(b stock.DailyBar) [6]model.Conversion {
	return [6]model.Conversion{b.Open, b.High, b.Low, b.Close, b.Volume, b.Amount}
}

func (e *Entry) rows() int {
	want := len(e.Conflicts) + len(e.Duplicates)
	if e.Record != nil {
		want++
	}
	return want
}

func (e *Entry) verifyRaw(version string, count int, price, volume, amount model.Unit, shares int64) bool {
	if e.rows() != count {
		e.add("rows", "raw_count")
	}
	return count > 0 && e.verify(version, stock.Final, price, volume, amount, shares)
}

// 归并结果必须能由来源原值和规格独立重建。即使双方归一值碰巧相等也不能跳过此步。
func (e *Entry) verify(version string, status stock.BarStatus, price, volume, amount model.Unit, shares int64) bool {
	if e.Record == nil {
		return false
	}
	b := e.Record.Value
	for _, extra := range e.Duplicates {
		if !reflect.DeepEqual(b, extra.Value) {
			e.add("rows", "duplicate_changed")
			break
		}
	}
	if status == stock.Final && b.Status != stock.Final {
		e.add("status", "not_final")
	} else if b.Status != status {
		e.add("status", "unexpected_status")
	}
	if b.Basis != stock.Unadjusted {
		e.add("basis", "not_unadjusted")
	}
	if b.Version != version {
		e.add("version", "version_mismatch")
	}
	units := [...]model.Unit{price, price, price, price, volume, amount}
	for i, v := range values(b) {
		currency := model.CurrencyCNY
		if names[i] == "volume" {
			currency = ""
		}
		if v.Source.Unit != units[i] || v.Source.Currency != currency {
			e.add(names[i], "unit")
		}
	}
	if len(e.Issues) > 0 {
		return false
	}

	in := stock.DailyInput{
		ID: b.ID, Date: b.Date, Version: b.Version, Basis: b.Basis, Status: b.Status,
		Open: b.Open.Source, High: b.High.Source, Low: b.Low.Source, Close: b.Close.Source,
		Volume: b.Volume.Source, Amount: b.Amount.Source,
	}
	if volume == model.UnitLot {
		in.Lot = &model.QuantitySpec{Per: model.UnitLot, Unit: model.UnitShare, Multiplier: model.DecimalFromInt(shares)}
	}
	expected, err := stock.NormalizeDaily(in)
	if err != nil {
		field := "daily"
		var cause *stock.FieldError
		if errors.As(err, &cause) {
			field = cause.Field
		}
		e.add(field, "invalid_source")
		return false
	}
	canonical := values(expected)
	for i, v := range values(b) {
		switch {
		case !reflect.DeepEqual(v.Spec, canonical[i].Spec):
			e.add(names[i], "unit")
		case !reflect.DeepEqual(v.Normalized, canonical[i].Normalized):
			e.add(names[i], "normalization")
		}
	}
	return len(e.Issues) == 0
}

func (d *Day) checkOnline(s longbridge.Specification) {
	e := &d.Online
	if !e.verifyRaw(s.Version(), len(d.Observations), s.PriceUnit, s.VolumeUnit, s.AmountUnit, s.SharesPerLot) {
		return
	}
	fields := values(e.Record.Value)
	for _, obs := range d.Observations {
		if obs.Page <= 0 || obs.Row <= 0 {
			e.add("position", "invalid_location")
		}
		sec, err := strconv.ParseInt(obs.Timestamp, 10, 64)
		date, dateErr := model.DateAt(time.Unix(sec, 0), zone)
		if err != nil || dateErr != nil || date != d.Date {
			e.add("timestamp", "day_mismatch")
		}
		for i, text := range [...]string{obs.Open, obs.High, obs.Low, obs.Close, obs.Volume, obs.Turnover} {
			n, err := model.ParseDecimal(text)
			// 保留来源小数位，连末尾的零也核对。成交量接口只接受整数。
			if err != nil || n != *fields[i].Source.Number || names[i] == "volume" && n.Scale() != 0 {
				e.add(names[i], "raw_mismatch")
			}
		}
	}
}

func (d *Day) checkFile(version string) {
	e := &d.File
	if !e.verifyRaw(version, len(d.Records), model.UnitCent, model.UnitShare, model.UnitCurrency, 0) {
		return
	}
	fields := values(e.Record.Value)
	date := strings.ReplaceAll(string(d.Date), "-", "")
	for _, row := range d.Records {
		raw := row.Raw
		if row.Input.Version != version {
			e.add("version", "version_mismatch")
		}
		if row.Input.Basis != stock.Unadjusted {
			e.add("basis", "not_unadjusted")
		}
		if row.Input.Status != stock.Final {
			e.add("status", "not_final")
		}
		// 原始读档与日线查询是两次独立读取。原字、首次映射、归并行必须一致。
		in := row.Input
		for i, v := range [...]model.Value{in.Open, in.High, in.Low, in.Close, in.Volume, in.Amount} {
			if !reflect.DeepEqual(v, fields[i].Source) {
				e.add(names[i], "file_mapping")
			}
		}
		if row.Member <= 0 || row.Number <= 0 || row.Offset != int64(row.Number-1)*32 {
			e.add("position", "invalid_location")
		}
		if strconv.FormatUint(uint64(raw.Date), 10) != date {
			e.add("date", "day_mismatch")
		}
		for i, word := range [...]uint32{raw.Open, raw.High, raw.Low, raw.Close, raw.Volume} {
			if word > math.MaxInt32 || model.DecimalFromInt(int64(word)) != *fields[i].Source.Number {
				e.add(names[i], "raw_mismatch")
			}
		}
		// 先验证文件归一值就是 binary32 的精确存储值，不能以“转回去相同”放过近似十进制数。
		amount, exact := e.Record.Value.Amount.Source.Number.Rat().Float32()
		if !exact || amount != math.Float32frombits(raw.AmountBits) {
			e.add("amount", "raw_mismatch")
		}
	}
}
