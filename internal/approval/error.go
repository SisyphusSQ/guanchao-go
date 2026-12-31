// Package approval 隔离逐件授权和受限材料解码回调中的私有错误。
package approval

import (
	"context"
	"errors"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Check 在回调交还控制权时检查取消，仅保留允许的分类与标准上下文错误。
// 未能分类的回调失败按调用点原有的 fallback 处理，原始错误不进入错误链。
func Check(ctx context.Context, err error, fallback model.ErrorKind, allowed ...model.ErrorKind) error {
	if err == nil {
		return ctx.Err()
	}
	var causes []error
	for _, kind := range allowed {
		if errors.Is(err, kind) {
			causes = append(causes, kind)
		}
	}
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, cause) {
			causes = append(causes, cause)
		}
	}
	if len(causes) == 0 {
		causes = append(causes, fallback)
	}
	if stop := ctx.Err(); stop != nil && !errors.Is(err, stop) {
		causes = append(causes, stop)
	}
	return errors.Join(causes...)
}
