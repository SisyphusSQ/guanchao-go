package sh1

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// Row 保留原始 15 列和盘后专列。Number 为物理行号，CleanedAt 仅保存 CSV 头中的清洗时间。
// PostVolume 和 PostAmount 不并入主盘量额，也不按猜测的乘数换算。
type Row struct {
	Number                 int
	Version                string
	CleanedAt              string        `json:"-"`
	Raw                    [15]string    `json:"-"`
	PostVolume, PostAmount model.Decimal `json:"-"`
}

// String 只显示行号，不打印用户行情。
func (r Row) String() string { return fmt.Sprintf("sh1 row=%d", r.Number) }

// GoString 同样不展开原始数据。
func (r Row) GoString() string { return r.String() }

type snapshot struct {
	byCode map[string][]entry
	issues []Location // 容器、头部或无法定位证券的错误。
}

type entry struct {
	row    Row
	day    model.Date
	values [6]model.Decimal
	bad    *Location
}

func read(in Input, version string) snapshot {
	s := snapshot{byCode: make(map[string][]entry)}
	t, err := table.ReadRows(in.Reader, table.Options{Format: in.Format, Member: in.Member, Sheet: in.Sheet, Limits: in.Limits})
	if err != nil {
		at := Location{Field: "file", kind: model.ErrParse, cause: err}
		var pos *table.Error
		if errors.As(err, &pos) {
			at.Row, at.Column = pos.Row, pos.Column
		}
		for _, kind := range []model.ErrorKind{model.ErrInvalidRequest, model.ErrUnsupported, model.ErrTransport} {
			if errors.Is(err, kind) {
				at.kind = kind
				break
			}
		}
		s.issues = append(s.issues, at)
		if len(t.Rows) == 0 {
			return s
		}
	}
	var cleaned string
	if in.Format == table.CSV && len(t.Rows) > 0 {
		header := t.Rows[0]
		if header.Number != 1 || len(header.Cells) != 2 || header.Cells[0].Raw != "HEAD:v1" {
			s.issues = append(s.issues, Location{header.Number, 1, "version", model.ErrUnsupported, ErrLayout})
			return s
		}
		cleaned = header.Cells[1].Raw
		const layout = "2006/01/02 15:04:05"
		if stamp, err := time.Parse(layout, cleaned); err != nil || stamp.Format(layout) != cleaned || stamp.Year() == 0 {
			s.issues = append(s.issues, Location{1, 2, "cleaned_at", model.ErrParse, model.ErrInvalidTime})
			return s
		}
		t.Rows = t.Rows[1:]
	}
	if len(t.Rows) == 0 {
		s.issues = append(s.issues, Location{Field: "file", kind: model.ErrParse, cause: ErrEmpty})
		return s
	}
	date := strings.ReplaceAll(string(in.Day), "-", "")
	for _, r := range t.Rows {
		code := r.Cells[0].Raw
		if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
			s.issues = append(s.issues, Location{r.Number, 1, "id", model.ErrData, model.ErrInvalidInstrumentID})
			continue
		}
		if !ashare.InShanghaiMainBoard(instrument(code)) {
			continue
		}
		e := entry{day: in.Day}
		if len(r.Cells) != len(e.row.Raw) {
			e.bad = &Location{r.Number, min(len(r.Cells), len(e.row.Raw)) + 1, "width", model.ErrParse, errors.Join(ErrLayout, table.ErrWidth)}
		} else {
			e.row = Row{Number: r.Number, Version: version, CleanedAt: cleaned}
			for i, c := range r.Cells {
				e.row.Raw[i] = c.Raw
			}
			e.bad = e.decode(r, date)
		}
		s.byCode[code] = append(s.byCode[code], e)
	}
	return s
}

func instrument(code string) model.InstrumentID {
	return model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: code}
}

var fields = [15]string{"id", "date", "pre_close", "open", "high", "low", "close", "volume", "amount", "iopv", "post_volume", "post_amount", "average", "minute_count", "trading_day"}

func (e *entry) decode(r table.Row, day string) *Location {
	for _, i := range []int{1, 14} {
		if r.Cells[i].Raw != day {
			return &Location{r.Number, i + 1, fields[i], model.ErrData, model.ErrInvalidTime}
		}
	}
	for i := 2; i <= 13; i++ {
		n, err := r.Cells[i].Decimal()
		if err != nil {
			return &Location{r.Number, i + 1, fields[i], model.ErrParse, err}
		}
		if (i == 10 || i == 11) && n.Sign() < 0 {
			return &Location{r.Number, i + 1, fields[i], model.ErrData, model.ErrInvalidValue}
		}
		switch i {
		case 3, 4, 5, 6, 7, 8:
			e.values[i-3] = n
		case 10:
			e.row.PostVolume = n
		case 11:
			e.row.PostAmount = n
		}
	}
	if volume := e.values[4]; volume.Scale() != 0 {
		if _, err := volume.Round(0, model.RoundExact); err != nil {
			return &Location{r.Number, 8, "volume", model.ErrData, err}
		}
	}
	// 使用公共日线校验，同时把高低矛盾等错误定位回原表坐标。
	if _, err := stock.NormalizeDaily(e.daily()); err != nil {
		var field *stock.FieldError
		if errors.As(err, &field) {
			for i, name := range fields {
				if name == field.Field {
					return &Location{r.Number, i + 1, name, model.ErrData, err}
				}
			}
		}
		return &Location{r.Number, 0, "daily", model.ErrData, err}
	}
	return nil
}

// 值接收者为每次查询隔离可写的 Number 指针，不向外暴露索引内存。
func (e entry) daily() stock.DailyInput {
	price := func(i int) model.Value {
		return model.Value{Number: &e.values[i], Unit: model.UnitCurrency, Currency: "CNY"}
	}
	return stock.DailyInput{
		ID: instrument(e.row.Raw[0]), Date: e.day, Basis: stock.Unadjusted, Status: stock.Provisional, Version: e.row.Version,
		Open: price(0), High: price(1), Low: price(2), Close: price(3),
		Volume: model.Value{Number: &e.values[4], Unit: model.UnitShare}, Amount: price(5),
	}
}
