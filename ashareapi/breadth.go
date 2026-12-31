package ashareapi

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// MarketBreadth 仅启用当期市场广度汇总，不含昨日日报或单券池。
	MarketBreadth Product = "cn_market_breadth"
	breadthPath           = "changedist"
)

// BreadthQuery 无日期、无场所筛选，只能请求供应商当前的汇总。
type BreadthQuery struct{}

// BreadthBucket 是来源分组表的一行。Table 和 Row 从 1 起，Range 只保留原区间标签。
// 不从标签推断边界是否包含端点，也不跨表合并同名区间。
type BreadthBucket struct {
	Table, Row int
	Range      string
	Count      int
}

// ReportedBreadth 是来源的股票家数和上涨占比。涨跌停按来源的收盘触价口径，
// 不能从中推算封板池、各交易所覆盖或未报家数。未知量为 nil。
type ReportedBreadth struct {
	Up, Down, Flat, Halted *int
	LimitUp, LimitDown     *int
	UpPercent              *model.Value
	Buckets                []BreadthBucket
	Zone, Upstream         string
	ServiceStale, Degraded bool
	ServiceAge, RetryAfter *time.Duration
	Reason                 string
}

// ErrBreadthCoverage 表示来源未提供可独立核验的股票范围和分母。
var ErrBreadthCoverage = errors.New("ashareapi: unverified market breadth coverage")

func (BreadthQuery) describe() (guanchao.Scope, error) {
	return guanchao.Scope{Market: model.MarketCN, Asset: model.AssetStock, Granularity: "snapshot"}, nil
}

var breadthEP = guanchao.NewEndpoint[BreadthQuery, ReportedBreadth]("stock.reported_breadth", BreadthQuery.describe)

// BreadthEndpoint 读取原报。采集时刻见 Meta.Collected，不能代替行情时刻。
func BreadthEndpoint() *guanchao.Endpoint[BreadthQuery, ReportedBreadth] {
	ep := *breadthEP
	return &ep
}

func (p *provider) registerBreadth(c *guanchao.Client) error {
	scope, _ := BreadthQuery{}.describe()
	return guanchao.RegisterFor(c, BreadthEndpoint(), Source, model.MethodOnline, []guanchao.Scope{scope}, builtin.Bind(Source, model.MethodOnline, p.breadth), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func (p *provider) breadth(ctx context.Context, _ BreadthQuery, cursor string) (guanchao.Page[ReportedBreadth], error) {
	var page guanchao.Page[ReportedBreadth]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	raw, err := p.read(ctx, breadthPath, nil)
	r := &page.Result
	r.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionUnknown, Coverage: model.Coverage{Market: model.MarketCN}}
	if errors.Is(err, model.ErrNotCovered) && !errors.Is(err, model.ErrRateLimited) {
		r.Completeness = model.NotCovered
		return page, nil
	}
	if err != nil {
		return page, err
	}
	r.Meta.Collected = &raw.Received
	v := ReportedBreadth{Zone: "Asia/Shanghai", Upstream: raw.Source, ServiceStale: raw.Stale, Degraded: raw.Degraded, Reason: safeReason(raw.Reason)}
	v.ServiceAge, v.RetryAfter = raw.serviceAge, raw.retryAfter
	fail := func(key string, kind model.ErrorKind, why error) {
		r.Failures = append(r.Failures, model.Failure{Object: "breadth." + key, Coverage: r.Meta.Coverage, Err: model.NewError(kind, why)})
	}
	if v.Reason == "rate_limited" || v.Reason == "upstream_rate_limited" {
		fail("service", model.ErrRateLimited, nil)
	} else if v.ServiceStale || v.Degraded {
		fail("service", model.ErrNotCovered, nil)
	}
	if raw.badTables {
		fail("tables", model.ErrProtocol, nil)
	}
	v.parseBuckets(raw.tables, fail)
	if len(raw.Data) == 0 && len(v.Buckets) == 0 && len(r.Failures) == 0 {
		r.Completeness = model.NotCovered
		if raw.waiting() {
			return page, raw.rejected(model.ErrNotCovered)
		}
		return page, nil
	}
	v.parse(raw.Data, fail)
	if v.Up == nil && v.Down == nil && v.Flat == nil && v.Halted == nil && v.LimitUp == nil && v.LimitDown == nil && v.UpPercent == nil && len(v.Buckets) == 0 {
		r.Completeness = model.Failed
		retainWait(raw, r)
		return page, nil
	}
	fail("scope", model.ErrNotCovered, ErrBreadthCoverage)
	fail("time", model.ErrNotCovered, model.ErrTimeUncertain)
	r.Records = []model.Record[ReportedBreadth]{{Value: v}}
	r.Completeness = model.Partial
	return page, nil
}

func (v *ReportedBreadth) parse(rows []json.RawMessage, fail func(string, model.ErrorKind, error)) {
	// 只取 structured 中有定义的指标。分组表、Markdown 和未知列不能填补缺项。
	fields := map[string][]json.RawMessage{}
	for _, row := range rows {
		var m map[string]json.RawMessage
		if json.Unmarshal(row, &m) != nil || m == nil {
			fail("row", model.ErrProtocol, nil)
			continue
		}
		for k, value := range m {
			fields[k] = append(fields[k], value)
		}
	}
	read := func(key, object string) string {
		values := fields[key]
		if len(values) == 0 {
			fail(object, model.ErrNotCovered, nil)
			return ""
		}
		if len(values) > 1 {
			fail(object, model.ErrData, guanchao.ErrKeyConflict)
			return ""
		}
		var value string
		if json.Unmarshal(values[0], &value) != nil {
			fail(object, model.ErrProtocol, nil)
			return ""
		}
		if strings.TrimSpace(value) == "" {
			fail(object, model.ErrNotCovered, nil)
			return ""
		}
		return strings.TrimSpace(value)
	}
	count := func(key, object string) *int {
		value := read(key, object)
		if value == "" {
			return nil
		}
		n, err := strconv.ParseUint(value, 10, 31)
		if err != nil {
			fail(object, model.ErrData, nil)
			return nil
		}
		valueInt := int(n)
		return &valueInt
	}
	v.Up, v.Down, v.Flat, v.Halted = count("上涨", "up"), count("下跌", "down"), count("平盘", "flat"), count("停牌", "halted")
	v.LimitUp, v.LimitDown = count("涨停", "limit_up"), count("跌停", "limit_down")
	if text := read("上涨占比", "up_percent"); text != "" {
		pct, err := model.ParseValue(text, model.UnitPercent, "")
		hundred := model.DecimalFromInt(100)
		if err != nil || !strings.HasSuffix(text, "%") || pct.Number == nil || pct.Number.Sign() < 0 || pct.Number.Cmp(hundred) > 0 {
			fail("up_percent", model.ErrData, nil)
		} else {
			v.UpPercent = &pct
		}
	}
}

func (v *ReportedBreadth) parseBuckets(tables [][]json.RawMessage, fail func(string, model.ErrorKind, error)) {
	for i, table := range tables {
		for j, raw := range table {
			var row map[string]json.RawMessage
			key := "tables." + strconv.Itoa(i+1) + "." + strconv.Itoa(j+1)
			if json.Unmarshal(raw, &row) != nil || row == nil {
				fail(key, model.ErrProtocol, nil)
				continue
			}
			label, count := row["区间"], row["家数"]
			if label == nil && count == nil {
				continue // 另一张表可能是重复的市场摘要。
			}
			if label == nil || count == nil {
				fail(key, model.ErrNotCovered, nil)
				continue
			}
			var name, text string
			if json.Unmarshal(label, &name) != nil || json.Unmarshal(count, &text) != nil {
				fail(key, model.ErrProtocol, nil)
				continue
			}
			name = strings.TrimSpace(name)
			text = strings.TrimSpace(text)
			if name == "" || text == "" {
				fail(key, model.ErrNotCovered, nil)
				continue
			}
			n, err := strconv.ParseUint(text, 10, 31)
			if err != nil {
				fail(key, model.ErrData, nil)
				continue
			}
			v.Buckets = append(v.Buckets, BreadthBucket{Table: i + 1, Row: j + 1, Range: name, Count: int(n)})
		}
	}
}
