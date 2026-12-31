package fx

import "github.com/SisyphusSQ/guanchao-go/v2/model"

// Reference 是按基准数量报价的单一参考价，不是人民币中间价或买卖报价。
// 例如原始 EUR/JPY 的 Quantity=1、Rate=172.23 表示 1 欧元对应 172.23 日元。
type Reference struct {
	Pair     Pair
	Quantity model.Decimal
	Rate     model.Decimal
}

// Validate 校验币种和方向。合法代码不代表某一来源实际提供这条序列。
func (p Pair) Validate() error { return p.validate() }

// Convert 从原报直接计算一次，不修改原报，不经第三币种交叉换算。
// 换算结果仅有 Prices.Rate；反向时按目标数量乘原始数量再除原报价格。
func (r Reference) Convert(f Format) (Conversion, error) {
	if err := f.validate(r.Pair); err != nil {
		return Conversion{}, err
	}
	if r.Quantity.Sign() <= 0 {
		return Conversion{}, ErrQuantity
	}
	if r.Rate.Sign() <= 0 {
		return Conversion{}, ErrPrice
	}
	return convert(Quote{Key: Key{Pair: r.Pair}, Quantity: r.Quantity, Prices: Prices{Rate: &r.Rate}}, f)
}
