package finance

import (
	"context"
	"errors"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// CapitalBasis 提供与正式利润表同版的普通股口径补充资料。
// 不以期末股本代替加权股数，不假设归母净利润都属于普通股股东。
type CapitalBasis struct {
	Report         ReportKey
	Version        string
	Published      model.Publication
	Reference      string
	OrdinaryProfit *model.Value `json:",omitempty"`
	WeightedShares *model.Value `json:",omitempty"`
	WeightedEquity *model.Value `json:",omitempty"`
}

// RatioQuery 使用本期正式报表及同一版的补充依据。AsOf 为所有材料的可知截止点。
// Capital 仅在计算 BasicEPS 或 WeightedROE 时使用。
type RatioQuery struct {
	Report     ReportKey
	AsOf       time.Time
	Indicators []Indicator
	Capital    *CapitalBasis
}

// Ratio 为 SDK 复算结果。原表与加权依据可独立复查。分子分母金额以报告币种主单位计，
// BasicEPS 的分母为股数，结果为每股金额。其余结果以小数比率表示。
type Ratio struct {
	Report       ReportKey
	AsOf         time.Time
	Indicator    Indicator
	Formula      string
	Numerator    *model.Decimal `json:",omitempty"`
	Denominator  *model.Decimal `json:",omitempty"`
	Value        *model.Value   `json:",omitempty"`
	Scale        int
	Rounding     model.Rounding
	Inputs       []Term        `json:",omitempty"`
	IncomeFiling *Filing       `json:",omitempty"`
	Capital      *CapitalBasis `json:",omitempty"`
	Issue        string        `json:",omitempty"`
}

var (
	// ErrMissingBasis 表示缺少普通股损益、加权股数或加权权益的可用证据。
	ErrMissingBasis = errors.New("weighted input unavailable")
	// ErrNegativeDenominator 表示本指标不对负分母给出常规比率。
	ErrNegativeDenominator = errors.New("negative financial denominator")
)

func (q RatioQuery) describe() (guanchao.Scope, error) {
	if q.AsOf.IsZero() || len(q.Indicators) == 0 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if err := q.Report.Validate(); err != nil {
		return guanchao.Scope{}, err
	}
	for _, indicator := range q.Indicators {
		if !indicator.valid() {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
	}
	return q.Report.scope(), nil
}

func ratioIssue(err error) (string, model.ErrorKind) {
	switch {
	case errors.Is(err, ErrMissingBasis):
		return "missing_basis", model.ErrNotCovered
	case errors.Is(err, model.ErrDivisionByZero):
		return "zero_denominator", model.ErrData
	case errors.Is(err, ErrNegativeDenominator):
		return "negative_denominator", model.ErrData
	case errors.Is(err, model.ErrUnsupported):
		return "disclosed_only", model.ErrUnsupported
	case errors.Is(err, ErrFilingConflict):
		return "version", model.ErrData
	case errors.Is(err, model.ErrNotCovered), errors.Is(err, model.ErrTimeUncertain), errors.Is(err, ErrMissingLine), errors.Is(err, ErrMissingAmount):
		return periodReason(err), model.ErrNotCovered
	default:
		return periodReason(err), model.ErrData
	}
}

// Ratios 只计算显式请求的指标。一个指标缺数不影响其他项，有部分证据时保留证据。
// 只有 Value 非空的项目可作为数值使用。披露口径另外通过 Disclosures 读取。
func (b *Book) Ratios(ctx context.Context, q RatioQuery) (model.Result[Ratio], error) {
	var out model.Result[Ratio]
	if _, err := q.describe(); err != nil {
		return out, model.NewError(model.ErrInvalidRequest, err)
	}
	out.Meta = origin(b.index.source, q.Report)
	out.Meta.Method, out.Meta.Origin = model.MethodCompute, model.OriginDerived
	c := ratioCalculation{ctx: ctx, query: q, book: b, tables: make(map[Kind]Statement)}
	for _, i := range q.Indicators {
		if err := ctx.Err(); err != nil {
			return model.Result[Ratio]{}, err
		}
		r := Ratio{Report: q.Report, AsOf: q.AsOf, Indicator: i, Scale: 8, Rounding: model.RoundHalfEven}
		err := c.calculate(&r)
		if ctx.Err() != nil {
			return model.Result[Ratio]{}, ctx.Err()
		}
		if err != nil {
			reason, kind := ratioIssue(err)
			r.Issue = reason
			out.Failures = append(out.Failures, statementFailure(q.Report, string(i)+"."+reason, kind, err))
		}
		if r.Value != nil || len(r.Inputs) > 0 || r.IncomeFiling != nil {
			out.Records = append(out.Records, model.Record[Ratio]{Value: r})
		}
	}
	switch {
	case len(out.Failures) == 0:
		out.Completeness = model.Complete
	case len(out.Records) > 0:
		out.Completeness = model.Partial
	default:
		out.Completeness = model.Failed
	}
	return out, out.Err()
}

var ratioEndpoint = guanchao.NewEndpoint[RatioQuery, Ratio]("finance.ratios", RatioQuery.describe)

// RatioEndpoint 返回本地财务指标计算端点。
func RatioEndpoint() *guanchao.Endpoint[RatioQuery, Ratio] { ep := *ratioEndpoint; return &ep }

// RegisterRatios 将财务指标计算注册为独立能力。
func (b *Book) RegisterRatios(c *guanchao.Client) error {
	return b.RegisterRatiosFor(c, guanchao.Local)
}

// RegisterRatiosFor 为指定环境注册财务指标计算，须核实底层资料的相应用途。
func (b *Book) RegisterRatiosFor(c *guanchao.Client, env guanchao.Environment) error {
	return registerBook(c, b, RatioEndpoint(), model.MethodCompute, b.Ratios, env)
}
