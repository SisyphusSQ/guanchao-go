package pcf

import (
	"context"
	"strconv"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// 同一字段名在不同格式甚至同一清单的不同层可能指代不同内容。
type names struct {
	etf, count, estimate, previous                        string
	code, name, market, quantity, flag, premium, discount string
}

func (f Format) fields() names {
	if f == SZSE10 || f == EFunds100 {
		n := names{
			etf: "SecurityID", count: "TotalRecordNum", estimate: "EstimateCashComponent", previous: "CashComponent",
			code: "UnderlyingSecurityID", name: "UnderlyingSymbol", market: "UnderlyingSecurityIDSource",
			quantity: "ComponentShare", flag: "SubstituteFlag", premium: "PremiumRatio", discount: "DiscountRatio",
		}
		if f == EFunds100 {
			n.etf, n.count = "FundID", "RecordNum"
		}
		return n
	}
	n := names{
		etf: "FundInstrumentID", count: "RecordNumber", estimate: "EstimatedCashComponent", previous: "PreCashComponent",
		code: "InstrumentID", name: "InstrumentName", market: "UnderlyingSecurityID",
		quantity: "Quantity", flag: "SubstitutionFlag", premium: "CreationPremiumRate", discount: "RedemptionDiscountRate",
	}
	if f == SSE21 {
		n.etf, n.count, n.estimate, n.previous = "Fundid1", "Recordnum", "EstimateCashComponent", "CashComponent"
	}
	return n
}

func (r row) date(field string) (model.Date, error) {
	s := r.get(field)
	if len(s) == 8 {
		if day, err := model.ParseDate(s[:4] + "-" + s[4:6] + "-" + s[6:]); err == nil {
			return day, nil
		}
	}
	return "", r.invalid(field, "日期应为有效的 YYYYMMDD")
}

func (r row) count(field string, actual int) (int, error) {
	n, err := strconv.ParseUint(r.get(field), 10, 32)
	if err != nil || int(n) != actual {
		return 0, r.invalid(field, "申报成分数与实际行数不符")
	}
	return int(n), nil
}

func (r row) value(field string, unit model.Unit, required bool) (model.Value, error) {
	var currency model.Currency
	if unit == model.UnitCurrency {
		currency = model.CurrencyCNY
	}
	v, err := model.ParseValue(r.get(field), unit, currency)
	if err != nil || required && v.Number == nil {
		return model.Value{}, r.invalid(field, "数值缺失或格式错误")
	}
	return v, nil
}

func (d document) basket(ctx context.Context, q Query) (Basket, error) {
	h, n := d.header, q.Format.fields()
	b := Basket{ETF: q.ETF, Day: q.Day, Format: q.Format, Header: h.fields, XMLRoot: d.root}
	if _, versioned := h.fields["Version"]; versioned && (q.Format == SSE21 || q.Format == SSEXML) {
		return Basket{}, h.invalid("Version", "沪市公告规范未定义该版本字段")
	}
	if h.get(n.etf) != q.ETF.Code {
		return Basket{}, h.invalid(n.etf, "ETF 二级市场代码不符")
	}
	switch q.Format {
	case EFunds100:
		if h.get("Version") != "null" {
			return Basket{}, h.invalid("Version", "管理人历史档案版本不符")
		}
	case SZSE10:
		if h.get("Version") != "1.0" {
			return Basket{}, h.invalid("Version", "不支持该文件版本")
		}
		if h.get("SecurityIDSource") != "102" {
			return Basket{}, h.invalid("SecurityIDSource", "必须是深交所清单")
		}
	case SSEXML, SSEDefinitionXML:
		if q.Format == SSEDefinitionXML {
			// 表 5 的 Version 是同一交易日内递增的传递序号，不是接口规格版本。
			raw := h.get("Version")
			if seq, err := strconv.ParseUint(raw, 10, 32); err != nil || seq == 0 || len(raw) > 8 {
				return Basket{}, h.invalid("Version", "定义文件的传递序号须为不超过 8 位的正整数")
			}
		}
		b.Mechanism = h.get("CreationRedemptionMechanism")
		switch b.Mechanism {
		case "0", "1", "3":
		default:
			return Basket{}, h.invalid("CreationRedemptionMechanism", "未知或预留的申赎模式")
		}
	}
	day, err := h.date("TradingDay")
	if err != nil {
		return Basket{}, err
	}
	if day != q.Day {
		return Basket{}, h.invalid("TradingDay", "业务日与预期不符")
	}
	b.Previous.Day, err = h.date("PreTradingDay")
	if err != nil {
		return Basket{}, err
	}
	if b.Previous.Day >= day {
		return Basket{}, h.invalid("PreTradingDay", "估值日须早于业务日")
	}
	b.CreationRedemptionUnit, err = h.value("CreationRedemptionUnit", model.UnitFundShare, true)
	if err != nil {
		return Basket{}, err
	}
	if unit := b.CreationRedemptionUnit.Number; unit.Sign() <= 0 || !unit.Rat().IsInt() {
		return Basket{}, h.invalid("CreationRedemptionUnit", "申赎单位须为正整数份")
	}
	b.MaxCashRatio, err = h.value("MaxCashRatio", model.UnitRatio, true)
	if err != nil {
		return Basket{}, err
	}
	if b.MaxCashRatio.Number.Sign() < 0 {
		return Basket{}, h.invalid("MaxCashRatio", "比例不能为负")
	}
	b.EstimatedCash, err = h.value(n.estimate, model.UnitCurrency, true)
	if err != nil {
		return Basket{}, err
	}
	b.Previous.Cash, err = h.value(n.previous, model.UnitCurrency, !q.Format.shanghaiXML())
	if err != nil {
		return Basket{}, err
	}
	b.Previous.NAVperCU, err = h.value("NAVperCU", model.UnitCurrency, !q.Format.shanghaiXML())
	if err != nil {
		return Basket{}, err
	}
	b.Previous.NAV, err = h.value("NAV", model.UnitCurrency, true)
	if err != nil {
		return Basket{}, err
	}
	if len(d.rows) == 0 {
		return Basket{}, h.invalid(n.count, "缺少篮子成分")
	}
	b.DeclaredCount, err = h.count(n.count, len(d.rows))
	if err != nil {
		return Basket{}, err
	}

	seen := make(map[[2]string]bool)
	shenzhen := 0
	for _, r := range d.rows {
		if err := ctx.Err(); err != nil {
			return Basket{}, err
		}
		c, err := r.component(b.Format, b.Mechanism, n)
		if err != nil {
			return Basket{}, err
		}
		key := [2]string{c.MarketID, c.Code}
		if seen[key] {
			return Basket{}, r.invalid(n.code, "同一市场的成分代码重复")
		}
		seen[key] = true
		if c.Venue == model.VenueXSHE {
			shenzhen++
		}
		b.Components = append(b.Components, c)
	}
	if q.Format == SZSE10 {
		count, err := h.count("RecordNum", shenzhen)
		if err != nil {
			return Basket{}, err
		}
		b.ShenzhenCount = &count
	}
	return b, nil
}
