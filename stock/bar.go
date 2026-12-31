package stock

import (
	"errors"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Period 是来源实际周期或明确请求的目标周期。日线仍走 DailyEndpoint。
type Period string

const (
	// Minute1、Minute5、Minute15、Minute30、Minute60 从实际场次开始分段。
	Minute1  Period = "1m"
	Minute5  Period = "5m"
	Minute15 Period = "15m"
	Minute30 Period = "30m"
	Minute60 Period = "60m"
	// Day 只作为 Aggregate 的输入周期使用。
	Day Period = "day"
	// Week 按场所交易日归入周一至周日。
	Week Period = "week"
	// Month 按场所交易日归入公历月。
	Month Period = "month"
)

func (p Period) width() time.Duration {
	switch p {
	case Minute1:
		return time.Minute
	case Minute5:
		return 5 * time.Minute
	case Minute15:
		return 15 * time.Minute
	case Minute30:
		return 30 * time.Minute
	case Minute60:
		return time.Hour
	}
	return 0
}

func (p Period) long() bool { return p == Week || p == Month }

// Label 表明来源报告的时间在周期中的位置。不猜测未声明的方向。
type Label string

const (
	// StartLabel 使用分钟区间左端点，或周月的首个应报交易日。
	StartLabel Label = "start"
	// EndLabel 使用分钟区间右端点，或周月截至查询时的末个应报交易日。
	EndLabel Label = "end"
)

// BarInput 复用未复权日线的量价、单位、完成状态与版本。
// 分钟线的 Date 是场所交易日，At 必填。周月线使用 Date 标记日期，At 留空。
type BarInput struct {
	DailyInput
	Period Period
	Label  Label
	At     *model.Instant `json:",omitempty"`
}

func (b BarInput) clone() BarInput {
	b.DailyInput = b.DailyInput.clone()
	b.At = copyOf(b.At)
	return b
}

// BarRequest 按交易日闭区间选择一只股票。AsOf 决定可见日历版本与时间进度，
// 不能替代输入数据的历史可见性。Halted 只填有证据确认整日不应报行的停牌日期及依据编号。
type BarRequest struct {
	ID       model.InstrumentID
	Dates    model.DateRange
	Period   Period
	Calendar *calendar.Calendar
	AsOf     time.Time
	Halted   map[model.Date]string
}

// Window 给出交易日期闭区间。分钟周期另有左闭右开的绝对时间段。
// Short 仅表示场次尾段短于名义分钟数，不表示发生缺报。
type Window struct {
	Dates model.DateRange
	Times *model.TimeRange `json:",omitempty"`
	Short bool
}

// Bar 保存一个有效价格区间。原生行保留时间标签。合成行采用末端标签，
// 价格、量额使用归一单位，原值与出处见 Inputs。Incomplete 表示已知缺口、日历矛盾或截断，
// 不能把其高低、量额或首末价当作完整周期。InProgress 表示按所用日历和 AsOf，
// 该周期尚未结束，不代表已收到当前时刻的值。是否定稿由 Status 独立表达。
type Bar struct {
	DailyBar
	Window     Window
	Period     Period
	Label      Label
	At         *model.Instant `json:",omitempty"`
	Count      int
	Incomplete bool
	InProgress bool `json:",omitzero"`
	Inputs     []model.Record[BarInput]
}

// BarGap 描述缺少的已结束区间、无有效输入的区间或被查询边界截断的周期。
// 原因可用 errors.Is 判断。来源分页与日历失败另见 Result.Failures。
type BarGap struct {
	Period Period
	Window Window
	Field  string
	Reason error `json:"-"`
}

// BarConflict 保留同一实际时间段的相异记录，均不参加合成。
type BarConflict struct {
	Window  Window
	Records []model.Record[BarInput]
}

// BarResult 同时保留输入出处与输出完整性。Pending 是已开始但尚未收到值的当前区间。
// Duplicates 仅列完全相同的多余行，Conflicts 不选取胜者。
type BarResult struct {
	Result     model.Result[Bar]
	Input      model.Provenance
	From       Period
	Gaps       []BarGap
	Pending    []Window
	Duplicates []model.Record[BarInput]
	Conflicts  []BarConflict
}

var (
	// ErrBarAlignment 表示标签、粒度、交易日或场次不相符。
	ErrBarAlignment = errors.New("bar outside declared interval")
	// ErrBarGap 表示应有区间没有可用输入。
	ErrBarGap = errors.New("missing bar")
	// ErrBarBoundary 表示查询截断了应报交易日，或截至查询时尚不能使用完整周期。
	ErrBarBoundary = errors.New("clipped bar period")
	// ErrBarConflict 表示同一时间段有冲突记录。
	ErrBarConflict = errors.New("conflicting bars")
	// ErrBarTerms 表示试图合并不同版本、币种等不一致口径。
	ErrBarTerms = errors.New("inconsistent bar terms")
)

// BarError 保留出错的交易日、来源时间和字段。错误文本不回显原值。
type BarError struct {
	Date  model.Date
	At    *model.Instant
	Field string
	cause error
}

func (e *BarError) Error() string { return "stock.bars: " + e.Field }

// Unwrap 允许识别具体分类。
func (e *BarError) Unwrap() error { return e.cause }

var bars = guanchao.NewEndpoint[BarRequest, BarInput]("stock.bars", barScope)

// BarEndpoint 是原生周月线及分钟线取页端点。使用 QueryBars 进行全区间日历与单位核验。
func BarEndpoint() *guanchao.Endpoint[BarRequest, BarInput] {
	ep := *bars
	return &ep
}

func barScope(q BarRequest) (guanchao.Scope, error) {
	if q.ID.Validate() != nil || q.ID.Asset != model.AssetStock || q.Dates.Validate() != nil || q.Calendar == nil || q.AsOf.IsZero() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if !q.Period.long() && q.Period.width() == 0 {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	info := q.Calendar.Info()
	if info.Market != q.ID.Market || info.Venue != q.ID.Venue {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	for d, ref := range q.Halted {
		if d.Validate() != nil || !q.Dates.Contains(d) || strings.TrimSpace(ref) == "" {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
	}
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: string(q.Period), Dates: &q.Dates}, nil
}
