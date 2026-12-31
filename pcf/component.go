package pcf

import "github.com/SisyphusSQ/guanchao-go/v2/model"

func venue(market string) model.Venue {
	switch market {
	case "101":
		return model.VenueXSHG
	case "102":
		return model.VenueXSHE
	case "103":
		return "XHKG"
	case "106":
		return model.VenueBJSE
	default:
		return ""
	}
}

func (r row) component(f Format, mechanism string, n names) (Component, error) {
	c := Component{Line: r.line, Fields: r.fields, Code: r.get(n.code), Name: r.get(n.name), Flag: r.get(n.flag)}
	if c.Code == "" {
		return Component{}, r.invalid(n.code, "缺少成分代码")
	}
	// 2.1 的第八列未启用，即使填有代码也只保留原列，不参与成分身份判定。
	if f == EFunds100 {
		// 历史披露的挂牌市场可以留空，不能借用后来的 XML 市场码和实物标识默认值。
		c.MarketID = r.get(n.market)
	} else if f != SSE21 {
		c.MarketID = r.get(n.market)
		switch c.MarketID {
		case "101", "102", "103", "105", "106", "9999":
		default:
			return Component{}, r.invalid(n.market, "未知或缺少市场代码")
		}
		if f.shanghaiXML() && mechanism == "1" && (c.MarketID == "9999" || c.MarketID == "105") {
			return Component{}, r.invalid(n.market, "该市场与申赎模式不符")
		}
		c.Venue = venue(c.MarketID)
	}
	rule, err := r.rule(f, mechanism, c, n)
	if err != nil {
		return Component{}, err
	}
	c.Rule = rule
	if f == EFunds100 {
		if rule != Allowed && r.get(n.premium) != "" {
			return Component{}, r.invalid(n.premium, "该替代规则不适用申购溢价")
		}
		if rule != Required {
			for _, field := range []string{"CreationCashSubstitute", "RedemptionCashSubstitute"} {
				if r.get(field) != "" {
					return Component{}, r.invalid(field, "该替代规则不适用替代金额")
				}
			}
		}
	}
	if f == SZSE10 {
		physical := c.Venue == model.VenueXSHE
		if _, present := r.fields["PhysicalCreationRedemption"]; present {
			switch r.get("PhysicalCreationRedemption") {
			case "Y":
				physical = true
			case "N":
				physical = false
			default:
				return Component{}, r.invalid("PhysicalCreationRedemption", "须为 Y 或 N")
			}
		}
		c.Physical = &physical
		c.Virtual = c.Code == "159900" && c.Venue == model.VenueXSHE
		if c.Virtual && rule != Required {
			return Component{}, r.invalid(n.flag, "虚拟券须为必须现金替代")
		}
	}
	if f.shanghaiXML() {
		if _, present := r.fields["SubstitutionCashAmount"]; present && rule != Refund && rule != Required {
			return Component{}, r.invalid("SubstitutionCashAmount", "该规则不适用替代金额")
		}
		if rule == Forbidden || rule == Required {
			for _, field := range []string{n.premium, n.discount} {
				if _, present := r.fields[field]; present {
					return Component{}, r.invalid(field, "该规则不适用溢折价比例")
				}
			}
		}
	}
	separateCash := f == SZSE10 || f == EFunds100
	if raw := r.get(n.quantity); raw != "" || !separateCash || rule != Required {
		qty, err := model.ParseDecimal(raw)
		if err != nil || qty.Sign() < 0 || f != SZSE10 && !qty.Rat().IsInt() ||
			!separateCash && qty.Cmp(model.DecimalFromInt(100000000)) >= 0 {
			return Component{}, r.invalid(n.quantity, "成分数量缺失或无效")
		}
		c.Quantity = &qty
	}

	rates := rule == Allowed || rule == Refund
	c.Premium, err = r.rate(n.premium, rates, f)
	if err != nil {
		return Component{}, err
	}
	c.Discount, err = r.rate(n.discount, rates && !separateCash, f)
	if err != nil {
		return Component{}, err
	}
	// 沪市只有一个替代金额。深市独立给出申购和赎回金额，不能相互代填。
	c.Cash, err = r.cash("SubstitutionCashAmount", !separateCash, rule == Required || rule == Refund)
	if err != nil {
		return Component{}, err
	}
	c.CreationCash, err = r.cash("CreationCashSubstitute", separateCash, rule == Required)
	if err != nil {
		return Component{}, err
	}
	c.RedemptionCash, err = r.cash("RedemptionCashSubstitute", separateCash, rule == Required)
	if err != nil {
		return Component{}, err
	}
	return c, nil
}

func (r row) rate(field string, required bool, f Format) (model.Value, error) {
	v, err := r.value(field, model.UnitRatio, required)
	if err != nil {
		return model.Value{}, err
	}
	if x := v.Number; x != nil && (x.Sign() < 0 || f != SZSE10 && f != EFunds100 && x.Cmp(model.DecimalFromInt(1)) >= 0) {
		return model.Value{}, r.invalid(field, "替代比例超出范围")
	}
	return v, nil
}

func (r row) cash(field string, applicable, required bool) (model.Value, error) {
	if !applicable {
		return model.ParseValue("", model.UnitCurrency, model.CurrencyCNY)
	}
	v, err := r.value(field, model.UnitCurrency, required)
	if err != nil {
		return model.Value{}, err
	}
	if v.Number != nil && v.Number.Sign() < 0 {
		return model.Value{}, r.invalid(field, "替代金额不能为负")
	}
	return v, nil
}

// 只有沪市 2.1 直接用不同数字区分退补。XML 的 1 还取决于申赎模式和成分市场。
func (r row) rule(f Format, mechanism string, c Component, n names) (Rule, error) {
	switch c.Flag {
	case "0":
		if f.shanghaiXML() && !(mechanism == "1" && c.MarketID == "101" || mechanism == "3" && c.MarketID == "105") {
			return "", r.invalid(n.flag, "禁止替代与市场或申赎模式不符")
		}
		return Forbidden, nil
	case "1", "2":
		if f.shanghaiXML() && mechanism == "3" {
			return "", r.invalid(n.flag, "银行间实物申赎不支持该替代标记")
		}
		if c.Flag == "2" {
			return Required, nil
		}
		if f.shanghaiXML() && (mechanism == "0" || c.MarketID != "101") {
			return Refund, nil
		}
		return Allowed, nil
	case "3", "5", "7":
		if f == SSE21 {
			return Refund, nil
		}
	case "4", "6", "8":
		if f == SSE21 {
			return Required, nil
		}
	}
	err := r.invalid(n.flag, "未知现金替代标记")
	err.flag = r.fields[n.flag]
	return "", err
}
