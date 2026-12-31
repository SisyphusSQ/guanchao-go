// Package index 区分在线场所标识与按编制方、代码和编制口径读取的获权指数文件。
// 仅处理原始披露，不重编指数或补齐历史。
package index

import (
	"errors"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Kind 区分分红处理口径，不能用价格指数替代全收益指数。
type Kind string

const (
	Price       Kind = "price"
	TotalReturn Kind = "total_return"
	NetReturn   Kind = "net_return"
)

// Key 是跨目录、行情、估值和成分记录共用的指数身份。
// Code 为编制方代码，Version 为编制方法版本，不是文件版本。
type Key struct {
	Market   model.Market
	Compiler string
	Code     string
	Version  string
	Kind     Kind
	Currency model.Currency
}

func given(s string) bool { return s != "" && strings.TrimSpace(s) == s }

// Validate 检查完整身份，保留原代码大小写及前导零。
func (k Key) Validate() error {
	if (model.Coverage{Market: k.Market}).Validate() != nil || !given(k.Compiler) || !given(k.Code) || !given(k.Version) ||
		k.Currency.Validate() != nil || k.Kind != Price && k.Kind != TotalReturn && k.Kind != NetReturn {
		return model.ErrInvalidRequest
	}
	return nil
}

// Evidence 分离文件版本、当前记录的公开时间和实际采集时间。
type Evidence struct {
	Version   string
	Published model.Publication
	Collected model.Instant
}

func (e Evidence) valid() bool {
	if !given(e.Version) || e.Collected.Time().IsZero() {
		return false
	}
	_, err := model.LatestPublished([]model.VersionTimes{{Published: e.Published}})
	return err == nil
}

// AliasPeriod 按业务日期和披露时间限定一个别名，可记录曾用名称、场所代码或两者。
type AliasPeriod struct {
	Name      string              `json:",omitempty"`
	ID        *model.InstrumentID `json:",omitempty"`
	Effective model.DateRange
	Evidence  Evidence
}

// Info 记录一种方法下的名称、发布范围与有效区间。Aliases 只存整段有效的场所代码。
// Publisher 是资料明确列出的发布方。History 仅指该版资料声明可得的历史范围，
// 可能早于发布日，不能替代基日、有效日期、已取得文件范围或逐日完整性检查。
type Info struct {
	Key          Key
	Name         string
	Scope        string
	Effective    model.DateRange
	Aliases      []model.InstrumentID
	Evidence     Evidence
	Publisher    string           `json:",omitempty"`
	BaseDate     model.Date       `json:",omitempty"`
	History      *model.DateRange `json:",omitempty"`
	AliasPeriods []AliasPeriod    `json:",omitempty"`
}

// Window 是文件声明的业务日范围。仅有单日快照时必须标明 Snapshot。
type Window struct {
	Dates    model.DateRange
	Snapshot bool
}

// Bar 是原始日线。四价按指数点数表示。量额保留源单位，缺列用 nil，不能补零。
type Bar struct {
	Day                    model.Date
	Evidence               Evidence
	Open, High, Low, Close *model.Decimal
	Volume, Amount         *model.Value
}

// Quotes 描述一个指数的成交统计范围和原始日线文件。
type Quotes struct {
	Window     Window
	Statistics string
	Rows       []Bar
}

// Basis 区分估值计算方法（含版本）与股本口径。每种组合独立查询。
type Basis struct {
	Method  string
	Capital string
}

// UnknownCapital 是来源未说明股本口径时的显式标记，仅允许查单日，不作跨日可比声明。
const UnknownCapital = "unknown"

func (b Basis) valid() bool { return given(b.Method) && given(b.Capital) }

// Ratios 原样保留估值日的市盈率、市净率（倍）及股息率（来源单位）。
// PE 记录静态或未注明期间的市盈率，依据写入 Basis.Method。滚动口径只填 PETTM。
type Ratios struct {
	Day           model.Date
	Evidence      Evidence
	PETTM, PB     *model.Decimal
	DividendYield *model.Value
	PE            *model.Decimal `json:",omitempty"`
}

// Estimates 是同一方法和股本口径的一组估值。
type Estimates struct {
	Basis  Basis
	Window Window
	Rows   []Ratios
}

// Series 是自备 JSON 文件中的一项。没有行情或估值时对应字段可省略。
type Series struct {
	Info       Info
	Daily      *Quotes
	Valuations []Estimates
	Members    []MemberFile
	Weights    []WeightFile
}

// Daily 返回值带完整身份、原始行及统计范围。Window 只声明文件范围，不是逐日齐全的保证。
type Daily struct {
	Key        Key
	Window     Window
	Statistics string
	Bar
}

// Valuation 返回值保留身份、方法、股本口径、覆盖范围及估值行。
type Valuation struct {
	Key    Key
	Window Window
	Basis  Basis
	Ratios
}

var (
	ErrSnapshotOnly  = errors.New("index: snapshot does not cover this date")
	ErrMissingDay    = errors.New("index: no record for expected trading day")
	ErrMissingField  = errors.New("index: requested field unavailable")
	ErrNotPublished  = errors.New("index: no version known by cutoff")
	ErrInvalidSeries = errors.New("index: inconsistent input series")
)

// 调用者可修改查询结果，不共享文件内部的指针或切片。
func copyOf[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func copyValue(v *model.Value) *model.Value {
	if v == nil {
		return nil
	}
	x := *v
	x.Number = copyOf(v.Number)
	return &x
}

func (e Evidence) clone() Evidence {
	e.Published.At = copyOf(e.Published.At)
	return e
}

func (b Bar) clone() Bar {
	b.Evidence = b.Evidence.clone()
	b.Open, b.High, b.Low, b.Close = copyOf(b.Open), copyOf(b.High), copyOf(b.Low), copyOf(b.Close)
	b.Volume, b.Amount = copyValue(b.Volume), copyValue(b.Amount)
	return b
}

func (v Ratios) clone() Ratios {
	v.Evidence = v.Evidence.clone()
	v.PE = copyOf(v.PE)
	v.PETTM, v.PB, v.DividendYield = copyOf(v.PETTM), copyOf(v.PB), copyValue(v.DividendYield)
	return v
}
