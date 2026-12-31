package cnb

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/fx"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const header = "Country|Currency|Amount|Code|Rate"

func edition(line string) (model.Date, int, error) {
	date, issue, ok := strings.Cut(line, "#")
	n, err := strconv.ParseUint(strings.TrimSpace(issue), 10, 31)
	if !ok || err != nil || n == 0 {
		return "", 0, model.ErrProtocol
	}
	// 现行英文实报使用空格。格式说明的首行示例用英文月缩写和点，正文另列数字月。
	for _, layout := range []string{"2 Jan 2006", "2.Jan.2006", "02.01.2006"} {
		if d, err := time.Parse(layout, strings.TrimSpace(date)); err == nil && d.Year() > 0 {
			return model.Date(d.Format(time.DateOnly)), int(n), nil
		}
	}
	return "", 0, model.ErrParse
}

type entry struct {
	ref fx.Reference
	err *model.QueryError
}

func readEntry(base model.Currency, amount, price string) entry {
	n, err := model.ParseDecimal(amount)
	if err != nil {
		return entry{err: model.NewError(model.ErrParse, err)}
	}
	if n.Sign() <= 0 {
		return entry{err: model.NewError(model.ErrData, fx.ErrQuantity)}
	}
	r, err := model.ParseDecimal(price)
	if err != nil {
		return entry{err: model.NewError(model.ErrParse, err)}
	}
	if r.Sign() <= 0 {
		return entry{err: model.NewError(model.ErrData, fx.ErrPrice)}
	}
	return entry{ref: fx.Reference{Pair: fx.Pair{Base: base, Counter: Counter}, Quantity: n, Rate: r}}
}

func decode(ctx context.Context, q Query, body []byte, out *model.Result[Observation]) error {
	if !utf8.Valid(body) {
		return model.ErrParse
	}
	lines := strings.Split(strings.TrimRight(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n"), "\n")
	if len(lines) < 3 {
		return model.NewError(model.ErrProtocol, guanchao.ErrTruncated)
	}
	if lines[1] != header {
		return model.ErrProtocol
	}
	day, issue, err := edition(lines[0])
	if err != nil {
		return err
	}
	if day < q.Date {
		out.Completeness = model.NotCovered
		return model.NewError(model.ErrNotCovered, fx.ErrDate)
	}
	if day > q.Date {
		return model.NewError(model.ErrProtocol, fx.ErrDate)
	}
	rates := map[model.Currency]entry{}
	for i := 2; i < len(lines); i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		// 1999–2001 年空行后的另一张表是计算汇率，不得混入市场参考价。
		if lines[i] == "" && day >= "1999-01-01" && day < "2002-01-01" && i+1 < len(lines) && lines[i+1] == header {
			break
		}
		f := strings.Split(lines[i], "|")
		if len(f) != 5 {
			return model.ErrProtocol
		}
		base := model.Currency(f[3])
		if base.Validate() != nil || base == Counter {
			return model.ErrProtocol
		}
		row := readEntry(base, f[2], f[4])
		if old, ok := rates[base]; ok && (old.err != nil || row.err != nil || old.ref != row.ref) {
			row = entry{err: model.NewError(model.ErrData, guanchao.ErrKeyConflict)}
		}
		rates[base] = row
	}
	for _, base := range q.Bases {
		row, ok := rates[base]
		if !ok {
			row.err = model.NewError(model.ErrNotCovered, nil)
		}
		if row.err != nil {
			out.Failures = append(out.Failures, model.Failure{Coverage: out.Meta.Coverage, Object: string(base) + ".CZK", Err: row.err})
			continue
		}
		out.Records = append(out.Records, model.Record[Observation]{Value: Observation{Date: day, Issue: issue, Zone: zone, Reference: row.ref}})
	}
	switch {
	case len(out.Records) == 0:
		out.Completeness = model.Failed
	case len(out.Failures) > 0:
		out.Completeness = model.Partial
	default:
		out.Completeness = model.Complete
	}
	return nil
}
