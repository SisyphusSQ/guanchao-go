package lixinger

import (
	"context"
	"encoding/json"
	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// CapitalField 保存一个原报股数和对应变动比例原值。比例倍率不推断。
// Amount 为股，不将流通 H 股算作 A 股，也不把股本变动解释为解禁。
// Amount.Missing 表示无数值。Absent 另列整个记录中没有出现的字段名。
type CapitalField struct {
	Amount      model.Value
	ChangeRatio *model.Decimal `json:",omitempty"`
}

// EquityChange 描述一次股本结构变动，公告日不代替生效日。
// ID 来自本次单股请求。Echoed 指来源另有对应代码回显。
type EquityChange struct {
	ID                                             model.InstrumentID
	Echoed                                         bool
	Zone                                           string
	Effective                                      model.Date
	Announced                                      model.Date `json:",omitempty"`
	Reason                                         string
	Total, CirculatingA, RestrictedA, CirculatingH CapitalField
	Absent                                         []string `json:",omitempty"`
}

var equityEP = guanchao.NewEndpoint[Query, EquityChange]("equity.capital_changes", Query.describe)

// EquityChangeEndpoint 返回股本变动端点，不会自动写入历史股本库。
func EquityChangeEndpoint() *guanchao.Endpoint[Query, EquityChange] {
	ep := *equityEP
	return &ep
}

func fetchEquity(ctx context.Context, q Query, cursor string) (guanchao.Page[EquityChange], error) {
	return rows(ctx, EquityChanges, q, cursor, q.parseEquity)
}

func (q Query) parseEquity(raw json.RawMessage) (EquityChange, error) {
	var v EquityChange
	var r struct{ StockCode, Date, DeclarationDate, ChangeReason string }
	var fields map[string]json.RawMessage
	if strictjson.DecodeExtensible(raw, &r) != nil || json.Unmarshal(raw, &fields) != nil {
		return v, model.ErrProtocol
	}
	d, err := date(r.Date)
	if err != nil || !q.Dates.Contains(d) || (r.StockCode != "" && r.StockCode != q.ID.Code) {
		return v, model.ErrData
	}
	v = EquityChange{ID: q.ID, Echoed: r.StockCode != "", Zone: zone, Effective: d, Reason: r.ChangeReason}
	v.Announced, err = date(r.DeclarationDate)
	if err != nil {
		return v, err
	}
	anyAmount := false
	for _, pair := range []struct {
		name string
		dst  *CapitalField
	}{
		{"capitalization", &v.Total}, {"outstandingSharesA", &v.CirculatingA},
		{"limitedSharesA", &v.RestrictedA}, {"outstandingSharesH", &v.CirculatingH},
	} {
		ratio := pair.name + "ChangeRatio"
		for _, name := range []string{pair.name, ratio} {
			if fields[name] == nil {
				v.Absent = append(v.Absent, name)
			}
		}
		n, err := decimal(fields[pair.name])
		if err != nil {
			return v, err
		}
		pair.dst.Amount = model.Value{Unit: model.UnitShare, Number: n}
		if n == nil {
			pair.dst.Amount.Missing = model.MissingEmpty
		} else {
			if n.Sign() < 0 || !n.Rat().IsInt() {
				return v, model.ErrData
			}
			anyAmount = true
		}
		pair.dst.ChangeRatio, err = decimal(fields[ratio])
		if err != nil {
			return v, err
		}
	}
	if !anyAmount {
		return v, model.ErrProtocol
	}
	return v, nil
}
