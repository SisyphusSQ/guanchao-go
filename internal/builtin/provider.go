// Package builtin 仅供 SDK 内部将确定的来源和方法绑定到适配器。
// 业务子包可通过公共注册入口接线，无需根包反向导入各个实现。
package builtin

import (
	"context"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// 内置历史日线的来源名由适配器和跨周期合成共用，避免 stock 反向导入适配器。
const (
	MoneyTree = "moneytree"
	TickFlow  = "tickflow"
	SH1       = "sh1"
)

// Provider 是内部绑定的具体类型。客户端只承认本类型，嵌入它的外部实现不能继承身份。
type Provider[Q, P any] struct {
	source string
	method model.Method
	fetch  func(context.Context, Q, string) (P, error)
}

// Bind 将 SDK 内部适配器的取页方法绑定到固定来源和取得方式。
func Bind[Q, P any](source string, method model.Method, fetch func(context.Context, Q, string) (P, error)) *Provider[Q, P] {
	return &Provider[Q, P]{source: source, method: method, fetch: fetch}
}

// Matches 检查绑定内容，不依据实现自报的能力授予准入。
func (p *Provider[Q, P]) Matches(source string, method model.Method) bool {
	return p != nil && p.fetch != nil && p.source == source && p.method == method
}

// FetchPage 调用已绑定的适配器。
func (p *Provider[Q, P]) FetchPage(ctx context.Context, q Q, cursor string) (P, error) {
	return p.fetch(ctx, q, cursor)
}
