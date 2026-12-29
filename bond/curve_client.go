package bond

import (
	"slices"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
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

// RegisterCurves 注册本地文件的原始节点。具体曲线和日期覆盖见查询结果。
func (b *Curves) RegisterCurves(c *guanchao.Client) error {
	if b == nil {
		return model.ErrInvalidRequest
	}
	return guanchao.Register(c, curveEndpoint, b.source, model.MethodFile, b.scopes(), provider[CurveQuery, CurvePoint](b.Lookup))
}

// RegisterSpreads 注册当前档案的基点差计算。
func (b *Curves) RegisterSpreads(c *guanchao.Client) error {
	if b == nil {
		return model.ErrInvalidRequest
	}
	return guanchao.Register(c, spreadEndpoint, b.source, model.MethodCompute, b.scopes(), provider[SpreadQuery, Spread](b.Spreads))
}
