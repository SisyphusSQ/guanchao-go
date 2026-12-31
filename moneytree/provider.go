package moneytree

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// Location 定位一次失败。Page 从 1 开始，Row 为含表头的 CSV 物理行号，0 表示整页。
// 受影响的证券和日期见对应的 model.Failure。
type Location struct {
	Page, Row int
	Field     string
	cause     error
}

// Error 只含页号、行号和公开字段名。
func (e *Location) Error() string {
	return fmt.Sprintf("moneytree page=%d row=%d field=%s", e.Page, e.Row, e.Field)
}

// Unwrap 保留安全错误分类和本地定位依据。
func (e *Location) Unwrap() error { return e.cause }

func (e *Location) failure(id model.InstrumentID, dates model.DateRange) model.Failure {
	kind := model.ErrProtocol
	var specific model.ErrorKind
	var query *model.QueryError
	switch {
	case errors.As(e.cause, &query):
		kind = query.Kind
	case errors.As(e.cause, &specific):
		kind = specific
	}
	return model.Failure{Instrument: &id, Object: e.Field, Coverage: model.Coverage{Market: id.Market, Dates: &dates},
		Err: model.NewError(kind, e)}
}

// 每个分片对应一个独立的文件。个股文件按请求区间筛选，日期文件只筛选证券。
type part struct {
	number                int
	symbol, path, version string
	dates                 model.DateRange
	next                  model.Date
}

func symbol(id model.InstrumentID) string {
	if id.Market == model.MarketCN && id.Venue == model.VenueBJSE && id.Asset == model.AssetStock &&
		strings.HasPrefix(id.Code, "920") && sourceSymbol.MatchString(id.Code+".BJ") {
		return id.Code + ".BJ"
	}
	if !ashare.InSHSZRange(id) {
		return ""
	}
	if id.Venue == model.VenueXSHG {
		return id.Code + ".SH"
	}
	return id.Code + ".SZ"
}

func (p *provider) selectPart(q stock.DailyRequest, cursor string) (part, error) {
	ticker := symbol(q.ID)
	if p.periods != nil {
		ticker = historicalSymbol(q.ID)
	}
	if !p.symbols[ticker] {
		return part{}, model.ErrUnsupported
	}
	// 存量代码切换前可能使用旧码，当前来源文件的回填不证明历史身份。
	if p.periods != nil {
		if !slices.ContainsFunc(p.periods[ticker], func(span model.DateRange) bool {
			return span.Contains(q.Dates.Start) && span.Contains(q.Dates.End)
		}) {
			return part{}, model.ErrNotCovered
		}
	} else if q.ID.Venue == model.VenueBJSE && q.Dates.Start < changedBJ {
		return part{}, model.ErrNotCovered
	}
	today, err := model.DateAt(time.Now(), "Asia/Shanghai")
	if err != nil || q.Dates.End > today {
		return part{}, model.ErrNotCovered
	}
	s := part{number: 1, symbol: ticker, dates: q.Dates}
	if !p.byDate {
		if cursor != "" {
			return part{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
		}
		s.version, s.path = OriginVersion, "/daily_kline/origin/"+ticker+".csv"
		return s, nil
	}

	// 不猜交易日。跨日只读取调用方独立确认的应有日期，不因空页跳过后续日期。
	days := slices.Clone(q.Expected)
	if q.Dates.Start == q.Dates.End {
		days = []model.Date{q.Dates.Start}
	} else if len(days) == 0 {
		return part{}, model.ErrInvalidRequest
	}
	slices.Sort(days)
	n, err := guanchao.PageNumber(cursor)
	if err != nil || n > len(days) {
		return part{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	day := days[n-1]
	s.number, s.dates = n, model.DateRange{Start: day, End: day}
	s.version, s.path = DateVersion, "/daily_kline/date/"+strings.ReplaceAll(string(day), "-", "")+".csv"
	if n < len(days) {
		s.next = days[n]
	}
	return s, nil
}

func (p *provider) load(ctx context.Context, s part) (*snapshot, *Location) {
	select {
	case p.gate <- struct{}{}:
		defer func() { <-p.gate }()
	case <-ctx.Done():
		return nil, &Location{s.number, 0, "wait", ctx.Err()}
	}
	if p.byDate && p.last != nil && p.last.day == s.dates.Start {
		return p.last, nil
	}
	signed, err := p.sign(ctx, s.path)
	if err != nil {
		return nil, &Location{s.number, 0, "sign", err}
	}
	raw, err := download(ctx, signed)
	if err != nil {
		return nil, &Location{s.number, 0, "download", err}
	}
	got, loc := p.parseCSV(ctx, s, raw)
	if loc == nil && p.byDate {
		p.last = got
	}
	return got, loc
}

func metadata(dates model.DateRange, collected model.Instant) model.Provenance {
	meta := model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate,
		Coverage: model.Coverage{Market: model.MarketCN, Dates: &dates}}
	if collected.String() != "" {
		meta.Collected = &collected
	}
	return meta
}

func (p *provider) fetch(ctx context.Context, q stock.DailyRequest, cursor string) (guanchao.Page[stock.DailyInput], error) {
	var page guanchao.Page[stock.DailyInput]
	s, err := p.selectPart(q, cursor)
	if err != nil {
		return page, err
	}
	snap, loc := p.load(ctx, s)
	if err := ctx.Err(); err != nil {
		return page, err
	}
	if p.byDate {
		page.Info.Number = s.number
	}
	result := &page.Result
	if loc != nil {
		result.Meta = metadata(q.Dates, model.Instant{})
		result.Failures = []model.Failure{loc.failure(q.ID, s.dates)}
	} else {
		result.Meta = metadata(q.Dates, snap.collected)
		for _, line := range snap.rows[s.symbol] {
			if err := ctx.Err(); err != nil {
				return guanchao.Page[stock.DailyInput]{}, err
			}
			in, bad := line.daily(q.ID, s)
			if bad != nil {
				// parseCSV 已逐行核实证券和日期，字段失败不代表缺少该交易日。
				bad.cause = errors.Join(bad.cause, stock.ErrInvalidDailyRow)
				dates := model.DateRange{Start: line.day, End: line.day}
				result.Failures = append(result.Failures, bad.failure(q.ID, dates))
				continue
			}
			meta := metadata(s.dates, snap.collected)
			result.Records = append(result.Records, model.Record[stock.DailyInput]{Value: in, Meta: &meta})
			if p.observe != nil {
				p.observe(line.observation(q.ID, s))
			}
		}
	}
	result.Completeness = model.Complete
	if len(result.Failures) == 0 {
		page.Info.More = s.next != ""
	} else {
		result.Completeness = model.Partial
		if len(result.Records) == 0 {
			result.Completeness = model.Failed
		}
		if s.next != "" {
			unread := &Location{s.number + 1, 0, "unread", model.NewError(model.ErrNotCovered, guanchao.ErrTruncated)}
			result.Failures = append(result.Failures, unread.failure(q.ID, model.DateRange{Start: s.next, End: q.Dates.End}))
		}
	}
	return page, nil
}
