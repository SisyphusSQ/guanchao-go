// Package reconcile 离线核对人民币股票的历史未复权日线、周期行情与原始证据。
// 不访问来源，不授予数据权限，也不把数值一致当作实盘验收结论。
package reconcile

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/longbridge"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/tdx"
)

// Request 针对双方均有依据覆盖的同一证券与历史日期闭区间。
// AsOf 是日历披露截止时刻。Halted 只填有独立依据且双方都不应报行的整日停牌及依据编号。
type Request struct {
	ID       model.InstrumentID
	Dates    model.DateRange
	Calendar *calendar.Calendar
	AsOf     time.Time
	Halted   map[model.Date]string
}

// Online 保存同一次在线查询的规格、已核定原文及归并结果。
type Online struct {
	Spec longbridge.Specification
	Raw  []longbridge.Observation `json:"-"`
	Bars stock.DailyResult        `json:"-"`
}

// File 保存同一个不可变文件的布局、版本、按物理顺序读取的记录及归并结果。
type File struct {
	Layout  tdx.Layout
	Version string
	Raw     model.Result[tdx.Record] `json:"-"`
	Bars    stock.DailyResult        `json:"-"`
}

// Source 保留来源覆盖及失败定位。Rows 含重复和冲突，Unique 为归并后无冲突的行数。
// Daily 另读原档，ReadFailures 单独保留读档故障。IndependentDaily 按映射成功的日线行计数，
// 只有来源版本唯一时才汇总 Version，逐日版本见 Entry。
type Source struct {
	Meta             model.Provenance
	Version          string
	Completeness     model.Completeness
	Rows, Unique     int
	Duplicates       int
	ConflictDays     int
	Failures         []model.Failure
	ReadCompleteness model.Completeness
	ReadFailures     []model.Failure
}

// Issue 定位未能确认的字段及原因。适配器直接报告的错误另见 Source.Failures。
type Issue struct {
	Field, Reason string
}

// Entry 是一天中一侧的证据。Missing 仅表示应有但无唯一可用记录且没有冲突组。
// Affected 表示受来源失败或覆盖限制影响。日线与冲突原值只供本机复核。
type Entry struct {
	Record                *model.Record[stock.DailyBar]  `json:"-"`
	Duplicates, Conflicts []model.Record[stock.DailyBar] `json:"-"`
	Missing, Affected     bool
	Issues                []Issue
	Version               string          `json:",omitempty"`
	Status                stock.BarStatus `json:",omitempty"`
}

// Verdict 是一对可比字段的数值关系，不代表整日或整批通过。
type Verdict string

const (
	// Equal 表示精确归一后相等。
	Equal Verdict = "equal"
	// Binary32 表示金额不相等，但在线十进制元按最近偶数舍入可重现文件位型。
	Binary32 Verdict = "binary32"
	// Excel64 表示文件价格与在线原价不等，但能重现 SH1 工作簿的 binary64 十进制尾数。
	Excel64 Verdict = "excel64"
	// Different 表示未解释的实差。
	Different Verdict = "different"
)

// Field 保留原值、归一值及换算依据，Converted 表示至少一侧进行了单位转换。
// IndependentDaily 的 Delta 是归一后在线减文件的精确差额，仅供本机核验。
type Field struct {
	Name         string
	Verdict      Verdict
	Converted    bool
	Online, File model.Conversion `json:"-"`
	Delta        *model.Decimal   `json:"-"`
}

// Day 保留逐日安排及状态。日历未知时 CalendarError 非空，不计算该日应有数。
// Fields 只在应有交易日双方各有一条通过核验的独立记录时生成。
// Daily 要求定稿，IndependentDaily 用 Provisional 标记来源尚未定稿的历史快照。
type Day struct {
	Date                 model.Date
	Status               calendar.Status
	CalendarVersion      string
	CalendarError        error `json:"-"`
	Halt                 string
	Expected, Unexpected bool
	Unresolved           bool
	ComparisonError      error `json:"-"`
	Online, File         Entry
	Observations         []longbridge.Observation `json:"-"`
	Records              []tdx.Record             `json:"-"`
	Fields               []Field
	Provisional          bool `json:",omitempty"`
}

// Report 区分日期数和字段数。Converted 另计发生单位换算的字段。
// 按只读方式持有输入中的记录和原值，调用方须在使用结束前保持这些数据不变。
type Report struct {
	ID           model.InstrumentID
	Dates        model.DateRange
	AsOf         time.Time
	Calendar     *calendar.Info
	Spec         longbridge.Specification
	Layout       tdx.Layout
	Online, File Source
	Days         []Day
	Snapshot     bool `json:",omitempty"` // IndependentDaily 核对历史快照，不使用 Spec 或 Layout。

	OpenDays, ExpectedDays    int
	UnknownDays, ComparedDays int
	UnresolvedDays            int
	Equal, Converted          int
	Binary32, Different       int
	Excel64                   int `json:",omitempty"`
	ProvisionalDays           int `json:",omitempty"` // 已比较且至少一侧未定稿的日期数。
}

// MarshalJSON 只在 Daily 报告中保存长桥规格与通达信布局。
func (r Report) MarshalJSON() ([]byte, error) {
	type plain Report
	if !r.Snapshot {
		return json.Marshal(plain(r))
	}
	return json.Marshal(struct {
		plain
		Spec   *longbridge.Specification `json:",omitempty"`
		Layout *tdx.Layout               `json:",omitempty"`
	}{plain: plain(r)})
}

// String 只打印计数，不展开受限记录。
func (r Report) String() string {
	if r.Snapshot {
		return fmt.Sprintf("expected=%d compared=%d provisional=%d unknown=%d unresolved=%d equal=%d converted=%d excel64=%d different=%d",
			r.ExpectedDays, r.ComparedDays, r.ProvisionalDays, r.UnknownDays, r.UnresolvedDays, r.Equal, r.Converted, r.Excel64, r.Different)
	}
	return fmt.Sprintf("expected=%d compared=%d unknown=%d unresolved=%d equal=%d converted=%d binary32=%d different=%d",
		r.ExpectedDays, r.ComparedDays, r.UnknownDays, r.UnresolvedDays, r.Equal, r.Converted, r.Binary32, r.Different)
}

// GoString 避免格式化时意外展开整批受限记录。
func (r Report) GoString() string { return r.String() }

// ErrUnresolved 表示没有完成任何窗口的有效核对、存在缺口、证据异常或实差。
// 可同时匹配适配器的原始错误。应检查随错误返回的报告。
var ErrUnresolved = errors.New("unresolved daily reconciliation")
