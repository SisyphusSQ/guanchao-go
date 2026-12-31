package top369

import (
	"encoding/json"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/sector"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

func (p Product) identity(q FlowQuery, raw json.RawMessage, batchCode, name string) (SectorFlow, error) {
	var h struct {
		Date, Code, Name string
		Level            *int
		Lead             string `json:"lead_stock"`
		Companies        *int   `json:"company_num"`
	}
	if json.Unmarshal(raw, &h) != nil || h.Date != string(q.Day) || h.Level != nil && *h.Level < 0 || h.Companies != nil && *h.Companies < 0 {
		return SectorFlow{}, model.ErrProtocol
	}
	kind := sector.Concept
	if p == IndustryFlows {
		// 行业序列的代码在批次上，概念的每一行都明示代码。
		kind = sector.Industry
		if h.Code == "" {
			h.Code = batchCode
		}
	}
	code := q.System.normalize(h.Code)
	if !codes[q.System].MatchString(code) || q.Code != "" && code != q.System.normalize(q.Code) {
		return SectorFlow{}, model.ErrProtocol
	}
	if h.Name == "" && q.Code != "" {
		h.Name = name
	}
	v := SectorFlow{RawCode: h.Code, Code: code, Name: h.Name, Level: h.Level, Day: q.Day, Zone: "Asia/Shanghai", CrossSection: q.Code == "",
		Key: sector.Key{Market: model.MarketCN, System: string(q.System), Kind: kind}}
	if q.System == THSConcept {
		v.CompanyCount, v.LeadName = h.Companies, h.Lead
	}
	return v, nil
}

func (v *SectorFlow) readNumbers(system System, raw json.RawMessage, fail func(string, model.ErrorKind, error)) {
	var data map[string]json.RawMessage
	if json.Unmarshal(raw, &data) != nil {
		fail("fields", model.ErrProtocol, nil)
		return
	}
	read := func(k string, u model.Unit, required bool) *model.Value {
		b, ok := data[k]
		if !ok {
			if required {
				fail(k, model.ErrNotCovered, nil)
			}
			return nil
		}
		n := &model.Value{Unit: u}
		if u == model.UnitCurrency {
			n.Currency = model.CurrencyCNY
		}
		if string(b) == "null" {
			n.Missing = model.MissingEmpty
			if required {
				fail(k, model.ErrNotCovered, nil)
			}
			return n
		}
		if b[0] != '-' && (b[0] < '0' || b[0] > '9') {
			fail(k, model.ErrProtocol, nil)
			return nil
		}
		d, err := (table.Cell{Raw: string(b)}).Decimal()
		if err != nil || d.Sign() < 0 && (k == "inflow" || k == "outflow" || k == "close") {
			fail(k, model.ErrData, model.ErrInvalidValue)
			return nil
		}
		n.Number = &d
		return n
	}
	v.Close = read("close", model.UnitIndexPoint, true)
	v.ChangePercent = read("pct_chg", model.UnitPercent, true)
	if system == EMIndustry || system == EMConcept {
		for _, b := range []struct {
			k   string
			dst *FlowBand
		}{
			{"main", &v.Main}, {"super_large", &v.SuperLarge}, {"large", &v.Large}, {"medium", &v.Medium}, {"small", &v.Small},
		} {
			b.dst.Net = read(b.k+"_net", model.UnitCurrency, true)
			b.dst.Percent = read(b.k+"_net_pct", model.UnitPercent, true)
		}
		return
	}
	if system == THSConcept {
		v.LeadChangePercent = read("lead_stock_pct_chg", model.UnitPercent, false)
	}
	v.Inflow = read("inflow", model.UnitCurrency, true)
	v.Outflow = read("outflow", model.UnitCurrency, true)
	v.NetInflow = read("net_inflow", model.UnitCurrency, true)
	for _, n := range []*model.Value{v.Inflow, v.Outflow, v.NetInflow} {
		if n == nil || n.Number == nil {
			return
		}
	}
	computed, err := v.Inflow.Number.Sub(*v.Outflow.Number)
	if err != nil {
		fail("difference", model.ErrData, err)
		return
	}
	diff, err := v.NetInflow.Number.Sub(computed)
	if err != nil {
		fail("difference", model.ErrData, err)
		return
	}
	v.Difference = &diff
	if diff.Sign() != 0 {
		fail("net_inflow", model.ErrData, ErrNetDifference)
	}
}
