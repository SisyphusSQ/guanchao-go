package guanchao

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// FieldUnit 是字段归一后的计量口径，金额必须同时给出币种。
type FieldUnit struct {
	Unit     model.Unit
	Currency model.Currency
}

// SourceContract 是给定业务请求的可比性声明。Definition 标识业务定义和版本，
// Basis 标识复权方式及基准，不适用时显式填 none。AsOf 为 nil 表示最新视图。
// Fields 列出每个可比字段的目标单位。名称必须是公开标识。
// Delay 是可接受的来源延迟上限。nil 表示未约定，指向零表示要求已知无延迟。
type SourceContract struct {
	Definition string
	Basis      string
	AsOf       *model.Instant
	Fields     map[string]FieldUnit
	Delay      *time.Duration
}

// ContractProvider 是允许显式切换的来源额外实现的接口。
// 按原始请求离线声明能实际提供的口径，不得发请求、读取凭据或改变查询。
type ContractProvider[Q any] interface {
	SourceContract(Q) (SourceContract, error)
}

// FallbackCandidate 是一个有序候选项。Authorized 由调用方按本次用途和账号确认，不能代替准入。
type FallbackCandidate struct {
	Selection  Selection
	Authorized bool
}

// FallbackPolicy 只允许在 On 明列的暂时故障下按顺序选择备用源。
// On 或 Candidates 为空时固定主源。启用切换时 Required 是本次请求的明确口径。
type FallbackPolicy struct {
	On         []model.ErrorKind
	Candidates []FallbackCandidate
	Required   SourceContract
}

// Rejection 标明未切换的具体原因。
type Rejection string

const (
	// RejectTrigger 表示错误、已有部分结果或上下文状态禁止继续切换。
	RejectTrigger Rejection = "trigger"
	// RejectPermission 表示调用方未确认有权按本次用途使用候选。
	RejectPermission Rejection = "permission"
	// RejectDuplicate 表示该来源已经尝试过。
	RejectDuplicate Rejection = "duplicate"
	// RejectCapability 表示请求未通过准入、注册或范围检查。
	RejectCapability Rejection = "capability"
	// RejectContract 表示缺少有效口径声明。
	RejectContract Rejection = "contract"
	// RejectDefinition 表示业务定义或版本不一致。
	RejectDefinition Rejection = "definition"
	// RejectBasis 表示复权方式或基准不一致。
	RejectBasis Rejection = "basis"
	// RejectAsOf 表示历史时点不一致。
	RejectAsOf Rejection = "as_of"
	// RejectFields 表示字段、目标单位或币种不一致。
	RejectFields Rejection = "fields"
	// RejectDelay 表示来源声明或实际结果缺少延迟证据，或超过要求的上限。
	RejectDelay Rejection = "delay"
)

// SourceAttempt 是一次查询或拒选的证据。Trigger 是前一实际来源的失败分类。
// Rejected 非空的候选未进入取页。Coverage 为实际提交的请求范围。
// Err 和 Failures 保留该来源自己的失败与具体范围。
type SourceAttempt struct {
	Source   string
	Method   model.Method
	Trigger  model.ErrorKind
	Rejected Rejection
	Coverage *model.Coverage
	Err      *model.QueryError
	Failures []model.Failure
}

// FallbackResult 仅保留最后一次实际查询的结果，最终来源和覆盖区间见 Result.Meta。
// Attempts 按顺序保留主源和所有已评估的候选。Stopped 表示整体提前停止的原因。
type FallbackResult[T any] struct {
	Result   model.Result[T]
	Attempts []SourceAttempt
	Stopped  Rejection
}

func (s SourceContract) valid() bool {
	if !publicName.MatchString(s.Definition) || !publicName.MatchString(s.Basis) ||
		(s.AsOf != nil && s.AsOf.String() == "") || len(s.Fields) == 0 || (s.Delay != nil && *s.Delay < 0) {
		return false
	}
	for name, u := range s.Fields {
		v := model.Value{Unit: u.Unit, Currency: u.Currency, Missing: model.MissingEmpty}
		if !publicName.MatchString(name) || v.Validate() != nil {
			return false
		}
	}
	return true
}

func (s SourceContract) mismatch(other SourceContract) Rejection {
	switch {
	case !s.valid() || !other.valid():
		return RejectContract
	case s.Definition != other.Definition:
		return RejectDefinition
	case s.Basis != other.Basis:
		return RejectBasis
	case (s.AsOf == nil) != (other.AsOf == nil) || (s.AsOf != nil && !s.AsOf.Time().Equal(other.AsOf.Time())):
		return RejectAsOf
	case !maps.Equal(s.Fields, other.Fields):
		return RejectFields
	}
	return ""
}

func checkContract[Q, T any](p Provider[Q, T], q Q, required SourceContract) (Rejection, *model.QueryError) {
	provider, ok := p.(ContractProvider[Q])
	if !ok {
		return RejectContract, nil
	}
	got, err := provider.SourceContract(q)
	if err != nil {
		return RejectContract, queryError(err)
	}
	if reason := required.mismatch(got); reason != "" {
		return reason, nil
	}
	if required.Delay != nil && (got.Delay == nil || *got.Delay > *required.Delay) {
		return RejectDelay, nil
	}
	return "", nil
}

// 空集只能看批次。每条记录的独立出处完整替代批次，后续页也可有不同的延迟。
func withinDelay[T any](result model.Result[T], limit time.Duration) bool {
	if len(result.Records) == 0 {
		return result.Meta.Delay != nil && *result.Meta.Delay <= limit
	}
	for _, row := range result.Records {
		delay := result.Meta.Delay
		if row.Meta != nil {
			delay = row.Meta.Delay
		}
		if delay == nil || *delay > limit {
			return false
		}
	}
	return true
}

func sourceAttempt(s Selection, trigger model.ErrorKind) SourceAttempt {
	a := SourceAttempt{Trigger: trigger}
	if publicName.MatchString(s.Source) {
		a.Source = s.Source
	}
	if validMethod(s.Method) {
		a.Method = s.Method
	}
	return a
}

// 错误链可能同时包含多项失败。即使其中一项超时，也不能用它覆盖另一项拒权或限流。
func switchable(err *model.QueryError, allowed []model.ErrorKind) bool {
	kind := err.Kind
	if (kind != model.ErrTimeout && kind != model.ErrTransport) || !slices.Contains(allowed, kind) || blocksRetry(err) {
		return false
	}
	for _, blocked := range []model.ErrorKind{
		model.ErrCanceled, model.ErrPartial,
		model.ErrInvalidRequest, model.ErrUnsupported, model.ErrNotCovered, model.ErrProtocol,
		model.ErrParse, model.ErrData, model.ErrInvalidResult,
	} {
		if errors.Is(err, blocked) {
			return false
		}
	}
	var httpErr *HTTPError
	if errors.As(err, &httpErr) {
		return httpErr != nil && httpErr.Retryable && httpErr.Kind == kind
	}
	// 适配器可以明确报告超时。普通传输失败可能是证书或其他永久错误。
	return kind == model.ErrTimeout && !errors.Is(err, model.ErrTransport)
}

func (out *FallbackResult[T]) record(a SourceAttempt, scope Scope, result model.Result[T], err error) {
	requested := scope.clone().coverage()
	a.Coverage = &requested
	if err != nil {
		a.Err, a.Failures = queryError(err), result.Failures
	}
	out.Result = result
	out.Attempts = append(out.Attempts, a)
}

func examineCandidate[Q, T any](c *Client, ep *Endpoint[Q, T], q Q, scope Scope, candidate FallbackCandidate,
	required SourceContract, seen map[string]bool, trigger model.ErrorKind) (Provider[Q, T], SourceAttempt) {
	s := candidate.Selection
	a := sourceAttempt(s, trigger)
	if !candidate.Authorized {
		a.Rejected = RejectPermission
		return nil, a
	}
	if seen[s.Source] {
		a.Rejected = RejectDuplicate
		return nil, a
	}
	p, requested, err := resolve(c, ep, s, q)
	if err != nil {
		a.Rejected, a.Err = RejectCapability, queryError(err)
		return nil, a
	}
	if !reflect.DeepEqual(requested, scope) {
		a.Rejected, a.Err = RejectCapability, queryError(model.ErrInvalidRequest)
		return nil, a
	}
	a.Rejected, a.Err = checkContract(p, q, required)
	return p, a
}

// QueryWithFallback 先执行指定主源，仅在没有部分成果、触发条件和各方口径均满足时切换。
// 成功时返回单一来源结果和完整轨迹。未成功时返回全部实际查询的错误，主源错误在前。
// 启用切换且指定 Required.Delay 时，完整结果缺少延迟证据或超限也会返回 ErrData，
// 保留实际结果并停止，不以此为由换源。
func QueryWithFallback[Q, T any](ctx context.Context, c *Client, ep *Endpoint[Q, T], primary Selection, q Q, policy FallbackPolicy) (FallbackResult[T], error) {
	var out FallbackResult[T]
	if err := ctx.Err(); err != nil {
		return out, queryError(err)
	}
	enabled := len(policy.On) > 0 && len(policy.Candidates) > 0
	limit := policy.Required.Delay
	if enabled && limit != nil && *limit < 0 {
		return out, model.ErrInvalidRequest
	}
	p, scope, err := resolve(c, ep, primary, q)
	first := sourceAttempt(primary, "")
	if err != nil {
		first.Rejected, first.Err = RejectCapability, queryError(err)
		out.Attempts = []SourceAttempt{first}
		return out, err
	}

	query := func(provider Provider[Q, T], selection Selection, attempt SourceAttempt) error {
		var inspect func(model.Result[T])
		timely := true
		if enabled && limit != nil {
			inspect = func(page model.Result[T]) { timely = timely && withinDelay(page, *limit) }
		}
		result, _, err := queryResolved(ctx, c, provider, selection, scope, q, inspect)
		if err == nil && !timely {
			out.Stopped, err = RejectDelay, model.ErrData
		}
		out.record(attempt, scope, result, err)
		return err
	}
	err = query(p, primary, first)
	if err == nil || !enabled || out.Stopped != "" {
		return out, err
	}
	failures := []error{err}
	seen := map[string]bool{primary.Source: true}
	trigger := out.Attempts[0].Err
	for index, candidate := range policy.Candidates {
		if stop := ctx.Err(); stop != nil {
			out.Stopped = RejectTrigger
			failures = append(failures, queryError(stop))
			break
		}
		if !switchable(trigger, policy.On) {
			out.Stopped = RejectTrigger
			break
		}
		if index == 0 {
			if reason, problem := checkContract(p, q, policy.Required); reason != "" {
				out.Stopped = reason
				if problem != nil {
					failures = append(failures, problem)
				}
				break
			}
		}
		next, a := examineCandidate(c, ep, q, scope, candidate, policy.Required, seen, trigger.Kind)
		if a.Rejected != "" {
			out.Attempts = append(out.Attempts, a)
			if a.Err != nil && (blocksRetry(a.Err) || errors.Is(a.Err, model.ErrCanceled)) {
				out.Stopped = RejectTrigger
				failures = append(failures, a.Err)
				break
			}
			continue
		}
		seen[a.Source] = true
		err = query(next, candidate.Selection, a)
		if err == nil {
			return out, nil
		}
		failures = append(failures, err)
		if out.Stopped != "" {
			break
		}
		trigger = out.Attempts[len(out.Attempts)-1].Err
	}
	return out, errors.Join(failures...)
}
