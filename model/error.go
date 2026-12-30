package model

import (
	"context"
	"encoding/json"
	"errors"
)

// ErrorKind 是可直接传给 errors.Is 的稳定错误分类。
type ErrorKind string

const (
	// ErrInvalidRequest 表示请求参数不合法。
	ErrInvalidRequest ErrorKind = "invalid_request"
	// ErrUnsupported 表示没有相应能力或该能力已停用。
	ErrUnsupported ErrorKind = "unsupported"
	// ErrNotCovered 表示本次范围不在可证明的覆盖内。
	ErrNotCovered ErrorKind = "not_covered"
	// ErrUnauthorized 表示缺少授权或访问被拒绝。
	ErrUnauthorized ErrorKind = "unauthorized"
	// ErrQuota 表示可用额度不足。
	ErrQuota ErrorKind = "quota"
	// ErrRateLimited 表示当前请求频率超过限制。
	ErrRateLimited ErrorKind = "rate_limited"
	// ErrCanceled 表示操作被取消。
	ErrCanceled ErrorKind = "canceled"
	// ErrTimeout 表示操作超时，不一定是调用方的上下文到期。
	ErrTimeout ErrorKind = "timeout"
	// ErrTransport 表示传输失败。
	ErrTransport ErrorKind = "transport"
	// ErrProtocol 表示响应不符合通信协议。
	ErrProtocol ErrorKind = "protocol"
	// ErrParse 表示数据无法按声明格式解析。
	ErrParse ErrorKind = "parse"
	// ErrData 表示数据虽可解析但违反业务契约。
	ErrData ErrorKind = "data"
	// ErrPartial 表示部分成功，须同时检查返回的记录和失败范围。
	ErrPartial ErrorKind = "partial"
	// ErrInvalidResult 表示返回结构或证据不满足公共结果契约。
	ErrInvalidResult ErrorKind = "invalid_result"
)

var errorKinds = [...]ErrorKind{
	ErrInvalidRequest, ErrUnsupported, ErrNotCovered, ErrUnauthorized, ErrQuota,
	ErrRateLimited, ErrCanceled, ErrTimeout, ErrTransport, ErrProtocol, ErrParse,
	ErrData, ErrPartial, ErrInvalidResult,
}

func (k ErrorKind) valid() bool {
	for _, known := range errorKinds {
		if k == known {
			return true
		}
	}
	return false
}

// Error 仅返回已知分类，不回显未经认可的文本。
func (k ErrorKind) Error() string {
	if !k.valid() {
		return string(ErrInvalidResult)
	}
	return string(k)
}

// QueryError 保留进程内的原始原因供 errors.Is 和 errors.As 判断。
// 格式化及 JSON 仅输出公共分类，绝不拼接供应商的错误文本。
type QueryError struct {
	Kind  ErrorKind
	cause error
}

// NewError 构造可分类的查询错误。cause 可为 nil，来源原始错误不进入结果元数据。
func NewError(kind ErrorKind, cause error) *QueryError {
	if !kind.valid() {
		kind = ErrInvalidResult
	}
	return &QueryError{Kind: kind, cause: cause}
}

// Error 返回安全的错误分类。
func (e QueryError) Error() string { return e.Kind.Error() }

// GoString 保证 %#v 也不展开私有原因。
func (e QueryError) GoString() string { return e.Error() }

// Unwrap 只向逐层打印错误链的代码公开分类，不交出可能含凭据的原始错误。
func (e QueryError) Unwrap() error { return e.Kind }

// Is 在原始原因链中匹配目标，并将上下文错误归到取消或超时分类。
func (e QueryError) Is(target error) bool {
	switch target {
	case ErrCanceled:
		if errors.Is(e.cause, context.Canceled) {
			return true
		}
	case ErrTimeout:
		if errors.Is(e.cause, context.DeadlineExceeded) {
			return true
		}
	}
	return errors.Is(e.cause, target)
}

// As 允许调用方在本进程内显式提取原始类型。提取的对象可能含隐私，不应直接记录。
func (e QueryError) As(target any) bool { return errors.As(e.cause, target) }

// 只将稳定分类和标准上下文原因带过 JSON 边界，未知的供应商错误不序列化。
type wireError struct {
	Kind     ErrorKind   `json:"kind"`
	Causes   []ErrorKind `json:"causes,omitempty"`
	Canceled bool        `json:"canceled,omitempty"`
	Deadline bool        `json:"deadline_exceeded,omitempty"`
}

// MarshalJSON 保留嵌套的公共错误分类和上下文状态，不保存原始原因对象。
func (e QueryError) MarshalJSON() ([]byte, error) {
	if !e.Kind.valid() {
		return nil, ErrInvalidResult
	}
	w := wireError{
		Kind:     e.Kind,
		Canceled: errors.Is(e.cause, context.Canceled),
		Deadline: errors.Is(e.cause, context.DeadlineExceeded),
	}
	for _, kind := range errorKinds {
		if kind != e.Kind && errors.Is(e.cause, kind) {
			w.Causes = append(w.Causes, kind)
		}
	}
	return json.Marshal(w)
}

// UnmarshalJSON 重建可用 errors.Is 判断的公共分类和上下文原因。
func (e *QueryError) UnmarshalJSON(data []byte) error {
	var w wireError
	if err := json.Unmarshal(data, &w); err != nil || !w.Kind.valid() {
		return ErrInvalidResult
	}
	var causes []error
	for _, kind := range w.Causes {
		if !kind.valid() {
			return ErrInvalidResult
		}
		causes = append(causes, kind)
	}
	if w.Canceled {
		causes = append(causes, context.Canceled)
	}
	if w.Deadline {
		causes = append(causes, context.DeadlineExceeded)
	}
	*e = QueryError{Kind: w.Kind, cause: errors.Join(causes...)}
	return nil
}

// ErrorKinds 返回错误链中所有公共分类，每类至多一次。不会把未知错误文本带入诊断。
func ErrorKinds(err error) []ErrorKind {
	var kinds []ErrorKind
	for _, kind := range errorKinds {
		if errors.Is(err, kind) || kind == ErrCanceled && errors.Is(err, context.Canceled) || kind == ErrTimeout && errors.Is(err, context.DeadlineExceeded) {
			kinds = append(kinds, kind)
		}
	}
	return kinds
}
