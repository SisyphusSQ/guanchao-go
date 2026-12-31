package ashareminute

import (
	"bytes"
	"context"
	"io"
	"time"

	"github.com/parquet-go/parquet-go"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// Parquet 的 timestamp[us] 是不含时区的钟面时间。原表按 Asia/Singapore 解读，
// 在本快照覆盖期间与上海同为 UTC+8。不能把 09:30 当作 UTC 时刻再加八小时。
var utc8 = time.FixedZone("UTC+8", 8*3600)

const (
	morningStart = 9*60 + 30
	morningEnd   = 11*60 + 30
	pmStart      = 13 * 60
	pmEnd        = 15 * 60
)

type tradingDay struct {
	opening *row
	regular []row
}

// 按已固定的 v1 列契约识别文件。时间字段必须是本地钟面上的微秒。
func schemaOK(schema *parquet.Schema) bool {
	names := []string{"symbol", "exchange", "timestamp", "open", "high", "low", "close", "volume", "turnover"}
	types := []parquet.Kind{parquet.ByteArray, parquet.ByteArray, parquet.Int64, parquet.Double, parquet.Double, parquet.Double, parquet.Double, parquet.Int64, parquet.Double}
	fields := schema.Fields()
	if len(fields) != len(names) {
		return false
	}
	for i, f := range fields {
		if !f.Leaf() || f.Repeated() || f.Name() != names[i] || f.Type().Kind() != types[i] {
			return false
		}
	}
	ts := fields[2].Type().LogicalType()
	return ts != nil && ts.Timestamp != nil && !ts.Timestamp.IsAdjustedToUTC && ts.Timestamp.Unit.Micros != nil
}

func read(ctx context.Context, body []byte, id model.InstrumentID, ex string, dates model.DateRange, days map[model.Date]*tradingDay) ([]Observation, []model.Date, error) {
	f, err := parquet.OpenFile(bytes.NewReader(body), int64(len(body)))
	if err != nil || !schemaOK(f.Schema()) {
		return nil, nil, model.ErrParse
	}
	reader := parquet.NewReader(f)
	defer reader.Close()
	start, _ := time.Parse(time.DateOnly, string(dates.Start))
	end, _ := time.Parse(time.DateOnly, string(dates.End))
	first, last := start.UnixMicro(), end.AddDate(0, 0, 1).UnixMicro()
	buf := make([]parquet.Row, 512)
	for {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		n, err := reader.ReadRows(buf)
		for _, v := range buf[:n] {
			if len(v) != 9 || string(v[0].ByteArray()) != id.Code || string(v[1].ByteArray()) != ex {
				return nil, nil, model.ErrProtocol
			}
			if v[2].IsNull() {
				return nil, nil, model.ErrParse
			}
			us := v[2].Int64()
			if us < first || us >= last {
				continue
			}
			for _, value := range v[3:] {
				if value.IsNull() {
					return nil, nil, model.ErrData
				}
			}
			wall := time.UnixMicro(us).UTC()
			date := model.Date(wall.Format(time.DateOnly))
			m := wall.Hour()*60 + wall.Minute()
			d := days[date]
			onGrid := m >= morningStart && m <= morningEnd || m > pmStart && m <= pmEnd
			if d == nil || wall.Second() != 0 || wall.Nanosecond() != 0 || !onGrid {
				return nil, nil, &calendar.DayError{Date: date, Err: stock.ErrBarAlignment}
			}
			r := row{minute: m, open: v[3].Double(), high: v[4].Double(), low: v[5].Double(), close: v[6].Double(), volume: v[7].Int64(), amount: v[8].Double()}
			if m == morningStart {
				if d.opening != nil {
					return nil, nil, &calendar.DayError{Date: date, Err: stock.ErrBarConflict}
				}
				d.opening = &r
			} else {
				d.regular = append(d.regular, r)
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, model.ErrParse
		}
	}
	var opening []Observation
	var missing []model.Date
	for d := dates.Start; d <= dates.End; d, _ = d.AddDays(1) {
		day := days[d]
		if day == nil {
			continue
		}
		if day.opening == nil {
			missing = append(missing, d)
			continue
		}
		at, in, err := day.opening.convert(id, d)
		if err != nil {
			return nil, nil, err
		}
		if _, err := stock.NormalizeDaily(in); err != nil {
			return nil, nil, err
		}
		opening = append(opening, Observation{At: at, Input: in})
		day.opening = nil
	}
	return opening, missing, nil
}
