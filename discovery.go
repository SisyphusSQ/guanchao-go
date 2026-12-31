package guanchao

import (
	"errors"

	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Environment 是查询的使用条件。组合时，路径必须满足所有指定位。
// 这些是声明的边界，不会探测主机、调度任务或隔离外部适配器的网络。
type Environment uint8

const (
	Local     Environment = 1 << iota // 本人本机主动使用，默认值
	Server                            // 本人控制的后台服务
	Scheduled                         // 调用方定时、无人值守调用
	Offline                           // 取数不需要网络
)

func (e Environment) valid() bool {
	return e != 0 && e & ^(Local|Server|Scheduled|Offline) == 0
}

// WithEnvironment 限定客户端所需的使用条件。例如定时在个人服务器取数传 Server|Scheduled。
// 未知位或空条件在发现和分派时返回 model.ErrInvalidRequest。
func WithEnvironment(required Environment) Option {
	return Option{apply: func(c *Client) { c.environment = required }}
}

// Offering 列出单条声明及其适用条件。Err 表明当前用途、准入或环境不满足。
// Err 为空仍需用 Check 核对具体请求，实际账号权限和在线可用性由来源响应确认。
type Offering struct {
	Capability
	Environments Environment
	Err          error
}

func (r registration) supports(required Environment) bool {
	return r.environments&required == required
}

func (c *Client) admit(key admission.Path, use admission.Use) error {
	if !c.environment.valid() {
		return model.ErrInvalidRequest
	}
	if !builtin.ReservedASCII(key.Source) {
		return nil
	}
	_, err := c.catalog.Check(key, use)
	if err == nil {
		return nil
	}
	if errors.Is(err, admission.ErrConditions) {
		return model.NewError(model.ErrUnauthorized, err)
	}
	return model.NewError(model.ErrUnsupported, err)
}

// Discover 按指定来源与获取方式列出声明副本，包含未获准的路径及原因。
// 不读取凭据或调用 Provider。空列表表示没有匹配的注册。顺序不代表优先级。
func (c *Client) Discover(selection Selection) []Offering {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var result []Offering
	for key, r := range c.routes {
		if key.Source != selection.Source || model.Method(key.Mode) != selection.Method {
			continue
		}
		o := Offering{Capability: r.capability, Environments: r.environments, Err: c.admit(key, selection.Use)}
		o.Scope = o.Scope.clone()
		if o.Err == nil && !r.supports(c.environment) {
			o.Err = model.ErrUnsupported
		}
		result = append(result, o)
	}
	return result
}
