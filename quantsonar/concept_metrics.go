package quantsonar

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ConceptMetrics 是单个板块的日度原报。RawChange、RawLeaderChange 和 RawTurnover
// 保留原数，未核倍率、涨跌及换手分母。总市值单位为万元，不代表成交额。
// 领涨股保留原码和名称，不根据名称反推证券身份。
type ConceptMetrics struct {
	Concept
	Leader, LeaderCode                      string
	RawChange, RawLeaderChange, RawTurnover *model.Decimal
	MarketValueTenThousands                 *model.Decimal
	Up, Down                                *int64
}

// ErrConceptBasis 表示来源未说明该日板块的分类版本、涨跌基准、倍率和盘中时点。
var ErrConceptBasis = errors.New("quantsonar: concept version, base, rate scale and intraday time unconfirmed")

var conceptMetricsEndpoint = guanchao.NewEndpoint[ConceptQuery, ConceptMetrics]("sector.reported_metrics", ConceptQuery.describe)

// ConceptMetricsEndpoint 使用 Concepts 产品一次取得板块名录和日度指标，不重复读取名录。
func ConceptMetricsEndpoint() *guanchao.Endpoint[ConceptQuery, ConceptMetrics] {
	ep := *conceptMetricsEndpoint
	return &ep
}

func fetchConceptMetrics(ctx context.Context, q ConceptQuery, cursor string) (guanchao.Page[ConceptMetrics], error) {
	var page guanchao.Page[ConceptMetrics]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	type rawMetric struct {
		label    Concept
		values   conceptWire
		position int
	}
	args, meta := q.parameters()
	pos := 0
	raw, err := rows(ctx, "/v1/market/concepts", args, meta, 6000, func(b json.RawMessage) (rawMetric, error) {
		pos++
		m := rawMetric{position: pos}
		var e error
		m.label, e = q.read(b, &m.values)
		return m, e
	})
	if err != nil {
		return page, err
	}
	checkConceptRows(&raw.Result, q.Code != "", func(m rawMetric) conceptKey { return conceptKey{code: m.label.Code} })
	out := &page.Result
	out.Meta, out.Completeness, out.Failures = raw.Result.Meta, raw.Result.Completeness, raw.Result.Failures
	if len(raw.Result.Records) == 0 {
		return page, nil
	}
	for _, rec := range raw.Result.Records {
		if err := ctx.Err(); err != nil {
			return guanchao.Page[ConceptMetrics]{}, err
		}
		row := rec.Value
		v := ConceptMetrics{Concept: row.label}
		v.read(row.values, func(field string, kind model.ErrorKind) {
			out.Failures = append(out.Failures, model.Failure{Object: "row." + strconv.Itoa(row.position) + "." + field, Coverage: meta.Coverage, Err: model.NewError(kind, nil)})
		})
		out.Records = append(out.Records, model.Record[ConceptMetrics]{Value: v})
	}
	out.Failures = append(out.Failures, model.Failure{Object: "basis", Coverage: meta.Coverage, Err: model.NewError(model.ErrNotCovered, ErrConceptBasis)})
	out.Completeness = model.Partial
	return page, nil
}

func (v *ConceptMetrics) read(r conceptWire, fail func(string, model.ErrorKind)) {
	text := func(name string, raw json.RawMessage) string {
		var s string
		if len(raw) > 0 && json.Unmarshal(raw, &s) != nil {
			fail(name, model.ErrProtocol)
		} else if s == "" {
			fail(name, model.ErrNotCovered)
		}
		return s
	}
	decimal := func(name string, raw json.RawMessage, nonnegative bool) *model.Decimal {
		x, err := number(raw, "", "")
		switch {
		case err != nil:
			fail(name, model.ErrData)
		case x.Number == nil:
			fail(name, model.ErrNotCovered)
		case nonnegative && x.Number.Sign() < 0:
			fail(name, model.ErrData)
		default:
			return x.Number
		}
		return nil
	}
	count := func(name string, raw json.RawMessage) *int64 {
		d := decimal(name, raw, true)
		if d == nil {
			return nil
		}
		n := d.Rat()
		if !n.IsInt() || !n.Num().IsInt64() {
			fail(name, model.ErrData)
			return nil
		}
		i := n.Num().Int64()
		return &i
	}
	v.Leader = text("leading", r.Leading)
	v.LeaderCode = text("leading_code", r.LeaderCode)
	v.RawChange = decimal("pct_change", r.Change, false)
	v.RawLeaderChange = decimal("leading_pct", r.LeaderChange, false)
	v.RawTurnover = decimal("turnover_rate", r.Turnover, true)
	v.MarketValueTenThousands = decimal("total_mv", r.Value, true)
	v.Up = count("up_num", r.Up)
	v.Down = count("down_num", r.Down)
}
