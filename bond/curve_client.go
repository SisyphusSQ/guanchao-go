package bond

import (
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var curveEndpoint = guanchao.NewEndpoint[CurveQuery, CurvePoint]("bond.curve", func(q CurveQuery) (guanchao.Scope, error) {
	dates, err := q.span()
	return termsScope(q.Market, "", dates), err
})
var spreadEndpoint = guanchao.NewEndpoint[SpreadQuery, Spread]("bond.spread", func(q SpreadQuery) (guanchao.Scope, error) {
	dates, err := q.span()
	return termsScope(q.Market, "", dates), err
})

// CurveEndpoint 返回文件查询端点。
func CurveEndpoint() *guanchao.Endpoint[CurveQuery, CurvePoint] { e := *curveEndpoint; return &e }

// SpreadEndpoint 返回本地利差计算端点。
func SpreadEndpoint() *guanchao.Endpoint[SpreadQuery, Spread] { e := *spreadEndpoint; return &e }

func (b *Curves) scopes() []guanchao.Scope {
	var out []guanchao.Scope
	for k := range b.rows {
		s := termsScope(k.Market, "", nil)
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// RegisterCurves 仅为本机注册自备档案的曲线原始节点。
func (b *Curves) RegisterCurves(c *guanchao.Client) error {
	return b.RegisterCurvesFor(c, guanchao.Local)
}

// RegisterCurvesFor 按已获准用途注册曲线原始节点，不注册利差计算。
func (b *Curves) RegisterCurvesFor(c *guanchao.Client, env guanchao.Environment) error {
	if b == nil {
		return model.ErrInvalidRequest
	}
	return guanchao.RegisterFor(c, curveEndpoint, b.source, model.MethodFile, b.scopes(), provider[CurveQuery, CurvePoint](b.Lookup), env)
}

// RegisterSpreads 仅为本机注册自备档案的利差计算。
func (b *Curves) RegisterSpreads(c *guanchao.Client) error {
	return b.RegisterSpreadsFor(c, guanchao.Local)
}

// RegisterSpreadsFor 按已获准用途注册利差计算，不注册原始节点。
// 利差结果包含可读的两侧节点，须确认允许处理和返回原数。
func (b *Curves) RegisterSpreadsFor(c *guanchao.Client, env guanchao.Environment) error {
	if b == nil {
		return model.ErrInvalidRequest
	}
	return guanchao.RegisterFor(c, spreadEndpoint, b.source, model.MethodCompute, b.scopes(), provider[SpreadQuery, Spread](b.Spreads), env)
}
