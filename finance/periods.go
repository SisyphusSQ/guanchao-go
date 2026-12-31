package finance

import (
	"context"
	"errors"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// PeriodMetric 是本次请求的金额或变化率。增长率用小数比率表示，0.1 表示 10%。
type PeriodMetric string

const (
	Reported   PeriodMetric = "reported" // 报告本期原列，亦适用于时点余额。
	Quarter    PeriodMetric = "quarter"  // 单季流量。
	YearToDate PeriodMetric = "ytd"      // 本财年初至报告期末。
	TTM        PeriodMetric = "ttm"      // 截至报告期末连续四个单季的合计。
	YoY        PeriodMetric = "yoy"      // 单季流量或期末余额与上年同季比较。
	QoQ        PeriodMetric = "qoq"      // 单季流量或期末余额与前一季比较。
	YTDYoY     PeriodMetric = "ytd_yoy"  // 年内累计流量与上财年同期累计比较。
)

var (
	// ErrNonAdditive 表示不能用该种期间运算处理时点余额。
	ErrNonAdditive = errors.New("operation not defined for balance")
	// ErrMissingAmount 表示给出了字段但没有可用金额。
	ErrMissingAmount = errors.New("missing financial amount")
	// ErrNegativeBase 表示本口径不对负基期输出增长率。
	ErrNegativeBase = errors.New("negative comparison base")
)

// PeriodQuery 的 Report.Period 从财年首月 1 日开始，到某一季末为止。
// AsOf 是所有输入共用的实际披露截止点。Metrics 明确指定所需项目，按请求顺序计算。
type PeriodQuery struct {
	Report  ReportKey
	AsOf    time.Time
	Account Account
	Metrics []PeriodMetric
}

// Term 是可独立核对的加项或减项。Sign 只取 1 或 -1。
type Term struct {
	Filing Filing
	Item   Item
	Sign   int
}

// ColumnGap 保留所求列的显式空项。该行不参与运算，金额仅由其他列推导。
type ColumnGap struct {
	Filing Filing
	Item   Item
}

// PeriodAmount 用同一币种主单位表达。Number 等于各项的归一化数值乘 Sign 后相加。
type PeriodAmount struct {
	Period   model.DateRange
	Currency model.Currency
	Number   model.Decimal
	Formula  string
	Inputs   []Term
	Gaps     []ColumnGap `json:",omitempty"`
}

// PeriodMeasure 中的金额查询读取 Current。变化率查询同时给出基期、差额与比率。
// Rate 为 nil 时没有给出增长率，不能按零解读。所有差额均用报告币种的主单位。
type PeriodMeasure struct {
	Report       ReportKey
	AsOf         time.Time
	Account      Account
	Metric       PeriodMetric
	Current      PeriodAmount
	Base         *PeriodAmount  `json:",omitempty"`
	Change       *model.Decimal `json:",omitempty"`
	Rate         *model.Decimal `json:",omitempty"`
	RateFormula  string         `json:",omitempty"`
	RateScale    int            `json:",omitempty"`
	RateRounding model.Rounding `json:",omitempty"`
	Issue        string         `json:",omitempty"`
}

// InputError 说明当时无法取得哪一份可比报表或字段。Absence 保留原表明示的缺数原因。
type InputError struct {
	Report  ReportKey
	Account Account
	Column  Column
	Absence Absence
	cause   error
}

// Error 给出不含原始金额和来源的描述。
func (e *InputError) Error() string { return "financial input unavailable" }

// Unwrap 返回底层字段或版本原因。
func (e *InputError) Unwrap() error { return e.cause }

func (q PeriodQuery) describe() (guanchao.Scope, error) {
	_, err := q.validate()
	return q.Report.scope(), err
}

func (q PeriodQuery) validate() (fiscalQuarter, error) {
	if q.AsOf.IsZero() || q.Account.Kind() == "" || len(q.Metrics) == 0 {
		return fiscalQuarter{}, model.ErrInvalidRequest
	}
	if err := q.Report.Validate(); err != nil {
		return fiscalQuarter{}, err
	}
	for _, m := range q.Metrics {
		switch m {
		case Reported, Quarter, YearToDate, TTM, YoY, QoQ, YTDYoY:
		default:
			return fiscalQuarter{}, model.ErrInvalidRequest
		}
	}
	return parseQuarter(q.Report.Period)
}

func periodReason(err error) string {
	switch {
	case errors.Is(err, model.ErrDivisionByZero):
		return "zero_base"
	case errors.Is(err, ErrNegativeBase):
		return "negative_base"
	case errors.Is(err, ErrNonAdditive):
		return "balance"
	case errors.Is(err, ErrIncomparable):
		return "period"
	case errors.Is(err, model.ErrTimeUncertain):
		return "uncertain"
	case errors.Is(err, ErrMissingAmount):
		return "absent"
	case errors.Is(err, ErrMissingLine):
		return "missing_line"
	case errors.Is(err, model.ErrNotCovered):
		return "missing_report"
	case errors.Is(err, model.ErrDecimalOverflow):
		return "overflow"
	default:
		return "data"
	}
}

// Periods 独立计算每个请求项。若比率不可算，已知本期、基期与差额仍会保留。
// 缺少本期时只返回对应的 Failure。用 errors.As 提取 InputError 定位缺失的期间。
func (b *Book) Periods(ctx context.Context, q PeriodQuery) (model.Result[PeriodMeasure], error) {
	var out model.Result[PeriodMeasure]
	f, err := q.validate()
	if err != nil {
		return out, model.NewError(model.ErrInvalidRequest, err)
	}
	out.Meta = origin(b.index.source, q.Report)
	out.Meta.Method, out.Meta.Origin = model.MethodCompute, model.OriginDerived
	c := periodCalculation{ctx: ctx, book: b, query: q, tables: make(map[model.DateRange]Statement)}
	for _, metric := range q.Metrics {
		if err := ctx.Err(); err != nil {
			return model.Result[PeriodMeasure]{}, err
		}
		value, err := c.measure(f, metric)
		if ctx.Err() != nil {
			return model.Result[PeriodMeasure]{}, ctx.Err()
		}
		if err != nil {
			value.Issue = periodReason(err)
			kind := model.ErrData
			if errors.Is(err, model.ErrNotCovered) || errors.Is(err, ErrMissingLine) || errors.Is(err, ErrMissingAmount) {
				kind = model.ErrNotCovered
			}
			out.Failures = append(out.Failures, statementFailure(q.Report, string(metric)+"."+value.Issue, kind, err))
		}
		if len(value.Current.Inputs) > 0 {
			out.Records = append(out.Records, model.Record[PeriodMeasure]{Value: value})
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

var periodEndpoint = guanchao.NewEndpoint[PeriodQuery, PeriodMeasure]("finance.periods", PeriodQuery.describe)

// PeriodEndpoint 返回财务期间计算端点。
func PeriodEndpoint() *guanchao.Endpoint[PeriodQuery, PeriodMeasure] { e := *periodEndpoint; return &e }

// RegisterPeriods 把自有报表的本地期间计算注册为独立能力。
func (b *Book) RegisterPeriods(c *guanchao.Client) error {
	return b.RegisterPeriodsFor(c, guanchao.Local)
}

// RegisterPeriodsFor 为指定环境注册财务期间计算，须核实底层报表的相应用途。
func (b *Book) RegisterPeriodsFor(c *guanchao.Client, env guanchao.Environment) error {
	return registerBook(c, b, PeriodEndpoint(), model.MethodCompute, b.Periods, env)
}
