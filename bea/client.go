// Package bea 读取美国经济分析局公开的 iCalendar 发布计划。
// 来源 U.S. Bureau of Economic Analysis。计划不代表已公布数据。
package bea

import (
	"bytes"
	"cmp"
	"context"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// Source 是本局公开日程订阅标识。
	Source       = "bea"
	origin       = "https://www.bea.gov"
	subscription = origin + "/news/schedule/ics/online-calendar-subscription.ics"
	zone         = "America/New_York"
)

// Config 由使用者提供受信任、无附加凭据且不会自行重定向或重试的单跳传输。
type Config struct {
	Transport http.RoundTripper       `json:"-"`
	Diagnose  func(gc.HTTPDiagnostic) `json:"-"`
}

// String 不展开传输配置。
func (Config) String() string { return "bea.Config" }

// GoString 不展开传输配置。
func (c Config) GoString() string { return c.String() }

// ScheduleQuery 获取当前完整订阅，按 Zone 指定的当地时间排序。
type ScheduleQuery struct{ Zone string }

// Event 是本次取得的计划。Reference 是源 UID，Known 仅证明本次接收时已可知。
// 只有日期时 LocalDates 覆盖全部可能日期，LocalTime 为空。无日期取消时二者均空。
type Event struct {
	macro.NamedPlan
	ReleaseZone string
	Zone        string
	LocalDates  *model.DateRange `json:",omitempty"`
	LocalTime   *time.Time       `json:",omitempty"`
}

var scope = gc.Scope{Market: "US", Granularity: "event"}
var schedule = gc.NewEndpoint[ScheduleQuery, Event]("macro.release_schedule", func(q ScheduleQuery) (gc.Scope, error) {
	_, err := model.DateAt(time.Now(), q.Zone)
	return scope, err
})

// ScheduleEndpoint 查询本局当前公开日程，不提供首次公开时刻或实际统计值。
func ScheduleEndpoint() *gc.Endpoint[ScheduleQuery, Event] {
	ep := *schedule
	return &ep
}

// NewClient 仅为 BEA 官方日程登记匿名 HTTPS 读取。单并发、间隔至少一分钟。
// 多实例和跨进程频率由使用者统筹。须明确选择 admission.PersonalResearch。
func NewClient(cfg Config, opts ...gc.Option) (*gc.Client, error) {
	if cfg.Transport == nil {
		return nil, model.ErrInvalidRequest
	}
	h := gc.HTTPConfig{Source: Source, Origin: origin, Transport: cfg.Transport, Diagnose: cfg.Diagnose, MaxResponseBytes: 8 << 20, Policy: gc.HTTPPolicy{MaxConcurrent: 1, MinInterval: time.Minute}}
	c := gc.NewClient(append([]gc.Option{gc.WithHTTP(h)}, opts...)...)
	p := builtin.Bind(Source, model.MethodOnline, fetch)
	if err := gc.RegisterFor(c, ScheduleEndpoint(), Source, model.MethodOnline, []gc.Scope{scope}, p, gc.Local|gc.Server|gc.Scheduled); err != nil {
		return nil, err
	}
	return c, nil
}

func fetch(ctx context.Context, q ScheduleQuery, cursor string) (gc.Page[Event], error) {
	var page gc.Page[Event]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, gc.ErrCursor)
	}
	resp, err := gc.DoHTTP(ctx, gc.HTTPRequest{Method: http.MethodGet, URL: subscription})
	if err != nil {
		return page, err
	}
	media, params, err := mime.ParseMediaType(resp.ContentType)
	if err != nil || resp.StatusCode != http.StatusOK || media != "text/plain" && media != "text/calendar" || params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8") {
		return page, model.ErrProtocol
	}
	received, err := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return page, err
	}
	plans, err := macro.ReadNamedICalendar(ctx, bytes.NewReader(resp.Body), zone, model.Publication{At: &received})
	if err != nil {
		return page, err
	}
	loc, err := time.LoadLocation(q.Zone)
	if err != nil {
		return page, model.ErrInvalidTime
	}
	out := &page.Result
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Coverage: model.Coverage{Market: "US"}, Origin: model.OriginRaw, Precision: model.PrecisionUnknown, Collected: &received}
	for _, p := range plans {
		if err := ctx.Err(); err != nil {
			return gc.Page[Event]{}, err
		}
		if strings.TrimSpace(p.Summary) == "" && p.Status != macro.Canceled {
			out.Failures = append(out.Failures, model.Failure{Object: "summary", Coverage: out.Meta.Coverage, Err: model.NewError(model.ErrNotCovered, nil)})
			continue
		}
		v := Event{NamedPlan: p, ReleaseZone: zone, Zone: q.Zone}
		if p.Planned != (model.Publication{}) {
			days, err := p.Planned.DatesIn(q.Zone)
			if err != nil {
				return gc.Page[Event]{}, err
			}
			v.LocalDates = &days
			if p.Planned.At != nil {
				if out.Meta.Precision == model.PrecisionUnknown {
					out.Meta.Precision = model.PrecisionSecond
				}
				t := p.Planned.At.Time().In(loc)
				v.LocalTime = &t
			} else {
				out.Meta.Precision = model.PrecisionDate
			}
		}
		out.Records = append(out.Records, model.Record[Event]{Value: v})
	}
	slices.SortFunc(out.Records, compare)
	switch {
	case len(out.Records) == 0:
		out.Completeness = model.Failed
	case len(out.Failures) > 0:
		out.Completeness = model.Partial
	default:
		out.Completeness = model.Complete
	}
	return page, nil
}

func compare(a, b model.Record[Event]) int {
	x, y := a.Value, b.Value
	switch {
	case x.LocalDates == nil && y.LocalDates != nil:
		return 1
	case x.LocalDates != nil && y.LocalDates == nil:
		return -1
	case x.LocalDates != nil && y.LocalDates != nil:
		if d := cmp.Compare(x.LocalDates.Start, y.LocalDates.Start); d != 0 {
			return d
		}
		switch {
		case x.LocalTime != nil && y.LocalTime != nil:
			if d := x.LocalTime.Compare(*y.LocalTime); d != 0 {
				return d
			}
		case x.LocalTime != nil:
			return -1
		case y.LocalTime != nil:
			return 1
		}
	}
	return cmp.Compare(x.Reference, y.Reference)
}
