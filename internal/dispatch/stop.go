// Package dispatch 统一同一来源内多次查询的停发规则。
package dispatch

import (
	"errors"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ErrBatchStopped 标记受前项限制而未分派的请求。
var ErrBatchStopped = errors.New("guanchao: batch stopped before dispatch")

// StopAfter 只向未发送项传递在线来源的限制分类。
// 前项的状态码、原始错误与失败范围不属于这些项。
func StopAfter(method model.Method, err error) error {
	if method != model.MethodOnline || err == nil {
		return nil
	}
	for _, kind := range []model.ErrorKind{model.ErrUnauthorized, model.ErrRateLimited, model.ErrQuota} {
		if errors.Is(err, kind) {
			return model.NewError(kind, ErrBatchStopped)
		}
	}
	return nil
}
