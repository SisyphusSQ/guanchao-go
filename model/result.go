package model

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
)

// Method 区分实际取得数据的方式。
type Method string

const (
	// MethodOnline 表示直连在线来源。
	MethodOnline Method = "online"
	// MethodFile 表示用户提供的文件。
	MethodFile Method = "file"
	// MethodCompute 表示本地计算。
	MethodCompute Method = "compute"
	// MethodCustom 表示调用方自定义的其他方式。
	MethodCustom Method = "custom"
)

// Origin 区分来源直接提供的值和经推导得到的值。
type Origin string

const (
	// OriginRaw 表示来源直接报告的值。
	OriginRaw Origin = "raw"
	// OriginDerived 表示推导值。
	OriginDerived Origin = "derived"
)

// TimePrecision 描述来源业务时间的精度，不代表采集时间的精度。
type TimePrecision string

const (
	// PrecisionUnknown 表示无法确定时间精度。
	PrecisionUnknown TimePrecision = "unknown"
	// PrecisionDate 表示仅有日期。
	PrecisionDate TimePrecision = "date"
	// PrecisionMinute 表示分钟精度。
	PrecisionMinute TimePrecision = "minute"
	// PrecisionSecond 表示秒精度。
	PrecisionSecond TimePrecision = "second"
	// PrecisionMillisecond 表示毫秒精度。
	PrecisionMillisecond TimePrecision = "millisecond"
	// PrecisionMicrosecond 表示微秒精度。
	PrecisionMicrosecond TimePrecision = "microsecond"
	// PrecisionNanosecond 表示纳秒精度。
	PrecisionNanosecond TimePrecision = "nanosecond"
)

// Coverage 限定一个市场及其业务日或绝对时间区间。
// Dates 与 Times 只能选择一种。无时间维度的名录等查询可只填 Market。
type Coverage struct {
	Market Market     `json:"market"`
	Dates  *DateRange `json:"dates,omitempty"`
	Times  *TimeRange `json:"times,omitempty"`
}

// Validate 核对市场标签、时间维度及区间边界。
func (c Coverage) Validate() error {
	switch {
	case !upperLabel.MatchString(string(c.Market)), c.Dates != nil && c.Times != nil:
		return ErrInvalidResult
	case c.Dates != nil:
		return c.Dates.Validate()
	case c.Times != nil:
		return c.Times.Validate()
	default:
		return nil
	}
}

// Provenance 描述批次或单条记录的出处。Source 只能填公开注册标识，禁止填入凭据、URL 或响应。
// Delay 为空表示延迟未知，指向零表示已知无延迟。JSON 以纳秒为单位。
type Provenance struct {
	Source    string         `json:"source"`
	Method    Method         `json:"method"`
	Coverage  Coverage       `json:"coverage"`
	Precision TimePrecision  `json:"precision"`
	Delay     *time.Duration `json:"delay_ns,omitempty"`
	Origin    Origin         `json:"origin"`
	Collected *Instant       `json:"collected,omitempty"`
}

var publicLabel = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,63}$`)

// Validate 拒绝原始地址、无效枚举、负延迟和缺少边界的区间。
func (p Provenance) Validate() error {
	if !publicLabel.MatchString(p.Source) || (p.Delay != nil && *p.Delay < 0) ||
		(p.Collected != nil && p.Collected.raw == "") {
		return ErrInvalidResult
	}
	switch p.Method {
	case MethodOnline, MethodFile, MethodCompute, MethodCustom:
	default:
		return ErrInvalidResult
	}
	switch p.Precision {
	case PrecisionUnknown, PrecisionDate, PrecisionMinute, PrecisionSecond,
		PrecisionMillisecond, PrecisionMicrosecond, PrecisionNanosecond:
	default:
		return ErrInvalidResult
	}
	if p.Origin != OriginRaw && p.Origin != OriginDerived {
		return ErrInvalidResult
	}
	return p.Coverage.Validate()
}

// String 只显示已通过校验的来源和方式。
func (p Provenance) String() string {
	if p.Validate() != nil {
		return ErrInvalidResult.Error()
	}
	return p.Source + " (" + string(p.Method) + ")"
}

// GoString 避免调试输出展开未经验证的元数据。
func (p Provenance) GoString() string { return p.String() }

// MarshalJSON 只允许合法的公开元数据进入 JSON。
func (p Provenance) MarshalJSON() ([]byte, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	type wire Provenance
	return json.Marshal(wire(p))
}

// Completeness 表达本次请求范围内的完整程度。零值不能作为成功结果。
type Completeness string

const (
	// Complete 表示已证明覆盖完整，允许没有记录。
	Complete Completeness = "complete"
	// Partial 表示部分范围成功，同时保留每项失败的定位信息。
	Partial Completeness = "partial"
	// NotCovered 表示请求范围不在来源覆盖内。
	NotCovered Completeness = "not_covered"
	// Failed 表示整批失败，没有可用记录。
	Failed Completeness = "failed"
)

// Record 保留一条强类型记录。Meta 为空时继承批次出处，非空时完整替代批次出处。
type Record[T any] struct {
	Value T           `json:"value"`
	Meta  *Provenance `json:"meta,omitempty"`
}

// Failure 定位失败的对象和范围。非证券类对象可填写公开的 Object 标识。
// 两个对象字段都为空时，失败适用于指定的整个 Coverage。
type Failure struct {
	Instrument *InstrumentID `json:"instrument,omitempty"`
	Object     string        `json:"object,omitempty"`
	Coverage   Coverage      `json:"coverage"`
	Err        *QueryError   `json:"error"`
}

// Validate 检查原因、对象和失败范围是否一致。
func (f Failure) Validate() error {
	if f.Err == nil || !f.Err.Kind.valid() || (f.Object != "" && !publicLabel.MatchString(f.Object)) {
		return ErrInvalidResult
	}
	if f.Instrument != nil {
		if err := f.Instrument.Validate(); err != nil {
			return err
		}
		// 来源有时把请求地址误填进代码列。仅拦截失败元数据中的地址，
		// 证券本地代码仍可包含冒号、点和斜杠。
		code := f.Instrument.Code
		_, query, _ := strings.Cut(code, "?")
		if f.Instrument.Market != f.Coverage.Market || strings.Contains(code, "://") ||
			strings.HasPrefix(code, "//") || strings.Contains(query, "=") {
			return ErrInvalidResult
		}
	}
	return f.Coverage.Validate()
}

// String 输出失败分类，不回显来源输入或对象内容。
func (f Failure) String() string {
	if f.Err == nil {
		return ErrInvalidResult.Error()
	}
	return f.Err.Error()
}

// GoString 保证调试输出仅含失败分类。
func (f Failure) GoString() string { return f.String() }

// MarshalJSON 拒绝无法定位或带有非法元数据的失败项。
func (f Failure) MarshalJSON() ([]byte, error) {
	if err := f.Validate(); err != nil {
		return nil, err
	}
	type wire Failure
	return json.Marshal(wire(f))
}

// Result 在同一批次中同时保留可用记录和各个失败范围。
type Result[T any] struct {
	Records      []Record[T]  `json:"records"`
	Meta         Provenance   `json:"meta"`
	Completeness Completeness `json:"completeness"`
	Failures     []Failure    `json:"failures,omitempty"`
}

func (r Result[T]) validState() bool {
	switch r.Completeness {
	case Complete:
		return len(r.Failures) == 0
	case Partial:
		// 已成功查询的对象也可能恰好没有记录。
		return len(r.Failures) > 0
	case NotCovered:
		return len(r.Records) == 0 && len(r.Failures) == 0
	case Failed:
		return len(r.Records) == 0 && len(r.Failures) > 0
	default:
		return false
	}
}

// Validate 只检查结构和元数据，不因合法的部分成功或整批失败返回错误。
func (r Result[T]) Validate() error {
	if !r.validState() {
		return ErrInvalidResult
	}
	if err := r.Meta.Validate(); err != nil {
		return err
	}
	for i := range r.Records {
		if meta := r.Records[i].Meta; meta != nil {
			if err := meta.Validate(); err != nil {
				return err
			}
		}
	}
	for _, failure := range r.Failures {
		if err := failure.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// Empty 只在完整成功、没有记录且元数据合法时返回 true。
func (r Result[T]) Empty() bool {
	return r.Completeness == Complete && len(r.Records) == 0 && r.Validate() == nil
}

// Err 将完整性和失败原因汇总为标准 Go 错误。部分结果同时匹配 ErrPartial 和各项失败原因。
// 即使返回非空错误，调用方也可依据 Completeness 处理已取得的记录。
func (r Result[T]) Err() error {
	if err := r.Validate(); err != nil {
		return err
	}
	var causes []error
	switch r.Completeness {
	case Complete:
		return nil
	case NotCovered:
		return ErrNotCovered
	case Partial:
		causes = append(causes, ErrPartial)
	}
	for _, failure := range r.Failures {
		causes = append(causes, failure.Err)
	}
	return errors.Join(causes...)
}

type wireResult[T any] Result[T]

// MarshalJSON 拒绝矛盾的完整性标志，没有记录时输出空数组。
func (r Result[T]) MarshalJSON() ([]byte, error) {
	if !r.validState() {
		return nil, ErrInvalidResult
	}
	// 批次、记录出处和失败项各自在编码时校验。
	if r.Records == nil {
		r.Records = []Record[T]{}
	}
	return json.Marshal(wireResult[T](r))
}

// UnmarshalJSON 校验成功后才整体替换，避免错误响应被当成空集。
func (r *Result[T]) UnmarshalJSON(data []byte) error {
	var decoded wireResult[T]
	if err := json.Unmarshal(data, &decoded); err != nil {
		return NewError(ErrParse, err)
	}
	// 空集按 [] 编码。字段丢失或 null 不能作为查询成功的证据。
	if decoded.Records == nil {
		return ErrInvalidResult
	}
	result := Result[T](decoded)
	if err := result.Validate(); err != nil {
		return err
	}
	*r = result
	return nil
}
