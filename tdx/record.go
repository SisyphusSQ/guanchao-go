package tdx

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"math/big"
	"strconv"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

const recordSize = 32

// Raw 按小端顺序保留全部八个字。AmountBits 是 float32 的原位型，Tail 未赋予业务含义。
type Raw struct {
	Date, Open, High, Low, Close uint32
	AmountBits, Volume, Tail     uint32
}

// Record 将成员与原字节位置关联到日线来源值。Member 与 Number 从 1 开始，Offset 从 0 开始。
type Record struct {
	Member, Number int
	Offset         int64
	Raw            Raw
	Input          stock.DailyInput
}

func words(b []byte) Raw {
	u := binary.LittleEndian.Uint32
	return Raw{
		Date: u(b), Open: u(b[4:]), High: u(b[8:]), Low: u(b[12:]), Close: u(b[16:]),
		AmountBits: u(b[20:]), Volume: u(b[24:]), Tail: u(b[28:]),
	}
}

func (raw Raw) date() (model.Date, error) {
	d := strconv.FormatUint(uint64(raw.Date), 10)
	if len(d) != 8 {
		return "", model.ErrInvalidTime
	}
	return model.ParseDate(d[:4] + "-" + d[4:6] + "-" + d[6:])
}

func cents(raw uint32) model.Value {
	n := model.DecimalFromInt(int64(raw))
	return model.Value{Number: &n, Unit: model.UnitCent, Currency: model.CurrencyCNY}
}

func (raw Raw) input(id model.InstrumentID, date model.Date, version string) (stock.DailyInput, string, error) {
	// 公开资料对整型有无符号有分歧，只解释两种读法一致的非负范围。
	for _, v := range []struct {
		field string
		word  uint32
	}{
		{"open", raw.Open}, {"high", raw.High}, {"low", raw.Low}, {"close", raw.Close}, {"volume", raw.Volume},
	} {
		if v.word > math.MaxInt32 {
			return stock.DailyInput{}, v.field, ErrLayout
		}
	}
	// binary32 到 binary64 的扩展精确。禁止用最短往返文本替代真实存储值。
	amount := new(big.Rat).SetFloat64(float64(math.Float32frombits(raw.AmountBits)))
	if amount == nil || amount.Sign() < 0 {
		return stock.DailyInput{}, "amount", model.ErrInvalidValue
	}
	scale, _ := amount.FloatPrec()
	yuan, err := model.FromRat(amount, scale, model.RoundExact)
	if err != nil {
		return stock.DailyInput{}, "amount", err
	}
	volume := model.DecimalFromInt(int64(raw.Volume))
	in := stock.DailyInput{
		ID: id, Date: date, Basis: stock.Unadjusted, Status: stock.Final, Version: version,
		Open: cents(raw.Open), High: cents(raw.High), Low: cents(raw.Low), Close: cents(raw.Close),
		Volume: model.Value{Number: &volume, Unit: model.UnitShare},
		Amount: model.Value{Number: &yuan, Unit: model.UnitCurrency, Currency: model.CurrencyCNY},
	}
	if _, err := stock.NormalizeDaily(in); err != nil {
		var field *stock.FieldError
		if errors.As(err, &field) {
			return stock.DailyInput{}, field.Field, err
		}
		return stock.DailyInput{}, "daily", err
	}
	return in, "", nil
}

func decode(ctx context.Context, r *model.Result[Record], m Member, index int, version string, b []byte) error {
	for offset := 0; offset < len(b); offset += recordSize {
		if err := ctx.Err(); err != nil {
			return err
		}
		loc := &Location{Member: index, Record: offset/recordSize + 1, Offset: int64(offset)}
		f := model.Failure{Instrument: &m.ID, Coverage: r.Meta.Coverage}
		kind := model.ErrData
		if len(b)-offset < recordSize {
			loc.Field, loc.cause = "length", io.ErrUnexpectedEOF
			kind = model.ErrParse
		} else {
			raw := words(b[offset:])
			loc.Raw = &raw
			date, err := raw.date()
			switch {
			case err != nil:
				loc.Field, loc.cause = "date", err
			case !m.Dates.Contains(date):
				// 超出资料声明范围的记录无法建立归属，不能伪装成正常筛选掉的数据。
				loc.Field, loc.cause = "coverage", model.ErrInvalidTime
			case !r.Meta.Coverage.Dates.Contains(date):
				continue
			default:
				in, field, err := raw.input(m.ID, date, version)
				if err == nil {
					record := Record{Member: index, Number: loc.Record, Offset: loc.Offset, Raw: raw, Input: in}
					r.Records = append(r.Records, model.Record[Record]{Value: record})
					continue
				}
				f.Coverage = coverage(model.DateRange{Start: date, End: date})
				loc.Field, loc.cause = field, err
				if errors.Is(err, ErrLayout) {
					kind = model.ErrUnsupported
				}
			}
		}
		f.Object, f.Err = loc.Field, model.NewError(kind, loc)
		r.Failures = append(r.Failures, f)
	}
	return nil
}
