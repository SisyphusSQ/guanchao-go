package calendar

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Request 显式指定场所、时区、日期闭区间和信息截止时刻。
type Request struct {
	Market model.Market
	Venue  model.Venue
	Zone   string
	Dates  model.DateRange
	AsOf   time.Time
}

var endpoint = guanchao.NewEndpoint[Request, Day]("calendar.sessions", describe)

// Endpoint 返回场所日历端点。自有适配器可复用该端点注册。
func Endpoint() *guanchao.Endpoint[Request, Day] {
	ep := *endpoint
	return &ep
}

func describe(q Request) (guanchao.Scope, error) {
	if q.AsOf.IsZero() || q.Venue == "" {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if _, err := model.DateAt(q.AsOf, q.Zone); err != nil {
		return guanchao.Scope{}, err
	}
	return guanchao.Scope{Market: q.Market, Venue: q.Venue, Granularity: "day", Dates: &q.Dates}, nil
}

func (i Info) meta(dates model.DateRange) model.Provenance {
	return model.Provenance{Source: i.Source, Method: i.Method, Origin: i.Origin, Precision: model.PrecisionDate,
		Coverage: model.Coverage{Market: i.Market, Dates: &dates}}
}

// Register 将调用方准备的日历注册为本机使用。
func (c *Calendar) Register(client *guanchao.Client) error {
	return c.RegisterFor(client, guanchao.Local)
}

// RegisterFor 按原场所、日期范围和获取方式登记日历。调用方须确认环境权限，不能占用内置来源标识。
func (c *Calendar) RegisterFor(client *guanchao.Client, env guanchao.Environment) error {
	i := c.info
	scope := guanchao.Scope{Market: i.Market, Venue: i.Venue, Granularity: "day", Dates: &i.Dates}
	return guanchao.RegisterFor(client, endpoint, i.Source, i.Method, []guanchao.Scope{scope}, c, env)
}

// FetchPage 实现单页场所日历查询。结果含已确认的开市与休市记录，失败项覆盖缺失区间。
func (c *Calendar) FetchPage(ctx context.Context, q Request, cursor string) (guanchao.Page[Day], error) {
	if cursor != "" {
		return guanchao.Page[Day]{}, model.ErrInvalidRequest
	}
	if q.Market != c.info.Market || q.Venue != c.info.Venue || q.Zone != c.info.Zone {
		return guanchao.Page[Day]{}, model.ErrUnsupported
	}
	r, err := c.rangeDays(ctx, q.Dates, q.AsOf, false)
	return guanchao.Page[Day]{Result: r}, err
}

// TradingDays 按日期升序返回开市日。全为已知休市日时为完整空集。
// 有缺口时同时返回已知记录和失败范围，不能用记录数判断查询完整性。
func (c *Calendar) TradingDays(ctx context.Context, dates model.DateRange, asOf time.Time) (model.Result[Day], error) {
	return c.rangeDays(ctx, dates, asOf, true)
}

func (c *Calendar) rangeDays(ctx context.Context, dates model.DateRange, asOf time.Time, openOnly bool) (model.Result[Day], error) {
	if err := dates.Validate(); err != nil {
		return model.Result[Day]{}, model.NewError(model.ErrInvalidRequest, err)
	}
	if asOf.IsZero() {
		return model.Result[Day]{}, model.ErrInvalidRequest
	}
	if !c.info.Dates.Contains(dates.Start) || !c.info.Dates.Contains(dates.End) {
		return model.Result[Day]{Meta: c.info.meta(dates), Completeness: model.NotCovered}, ErrOutside
	}
	r := model.Result[Day]{Meta: c.info.meta(dates), Completeness: model.Complete}
	fail := func(start, end model.Date, err error) {
		kind, object := model.ErrData, "calendar.day"
		switch {
		case errors.Is(err, context.Canceled):
			kind = model.ErrCanceled
		case errors.Is(err, context.DeadlineExceeded):
			kind = model.ErrTimeout
		case errors.Is(err, ErrUnpublished):
			kind, object = model.ErrNotCovered, "calendar.unpublished"
		case errors.Is(err, ErrGap):
			kind, object = model.ErrNotCovered, "calendar.gap"
		case errors.Is(err, ErrConflict):
			object = "calendar.conflict"
		case errors.Is(err, model.ErrTimeUncertain):
			object = "calendar.publication"
		}
		r.Failures = append(r.Failures, model.Failure{
			Object:   object,
			Coverage: model.Coverage{Market: c.info.Market, Dates: &model.DateRange{Start: start, End: end}},
			Err:      model.NewError(kind, &DayError{Date: start, Err: err}),
		})
	}
	// 对连续缺口只生成一个闭区间，避免为未发布的多年范围分配逐日错误。
	next := dates.Start
	i, _ := slices.BinarySearch(c.dates, next)
	known := false
	for {
		if err := ctx.Err(); err != nil {
			fail(next, dates.End, err)
			break
		}
		if i == len(c.dates) || c.dates[i] > dates.End {
			fail(next, dates.End, ErrGap)
			break
		}
		date := c.dates[i]
		if next < date {
			end, _ := date.AddDays(-1) // 已有范围内更早的合法日期 next。
			fail(next, end, ErrGap)
		}
		day, err := c.lookup(date, asOf)
		if err != nil {
			fail(date, date, err)
		} else {
			known = true
			if !openOnly || day.Status == Open {
				r.Records = append(r.Records, model.Record[Day]{Value: day.clone()})
			}
		}
		if date == dates.End {
			break
		}
		next, _ = date.AddDays(1) // date 严格小于合法的结束日。
		i++
	}
	if len(r.Failures) > 0 {
		r.Completeness = model.Failed
		if known {
			r.Completeness = model.Partial
		}
	}
	return r, r.Err()
}
