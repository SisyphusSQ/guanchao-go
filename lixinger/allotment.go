package lixinger

import (
	"context"
	"encoding/json"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Allotments 是按公告日查找的 A 股配股原报，不含增发。
const Allotments Product = "allotment"

// Allotment 分开公告日、除权日与原报数量。
// Ratio 未说明每股或每十股，Price 沿用 Currency，Issued 是实际配股数量原数。
// 原报未核实倍率，不自动将其填入 equity.Action。nil 表示未报，不是零。
type Allotment struct {
	ID                   model.InstrumentID
	Echoed               bool
	Zone                 string
	Announced            model.Date
	ExDate               model.Date `json:",omitempty"`
	Currency             string
	Ratio, Price, Issued *model.Decimal
}

var allotmentsEP = guanchao.NewEndpoint[Query, Allotment]("equity.reported_allotments", Query.describe)

// AllotmentEndpoint 获取单股闭区间原报。日期范围只筛公告日。
func AllotmentEndpoint() *guanchao.Endpoint[Query, Allotment] { ep := *allotmentsEP; return &ep }

func fetchAllotments(ctx context.Context, q Query, cursor string) (guanchao.Page[Allotment], error) {
	return rows(ctx, Allotments, q, cursor, q.allotment)
}

func (q Query) allotment(raw json.RawMessage) (Allotment, error) {
	var x struct {
		StockCode, Date, ExDate, Currency               string
		AllotmentRatio, AllotmentPrice, AllotmentShares json.RawMessage
	}
	if strictjson.DecodeExtensible(raw, &x) != nil || x.StockCode != "" && x.StockCode != q.ID.Code {
		return Allotment{}, model.ErrProtocol
	}
	v := Allotment{ID: q.ID, Echoed: x.StockCode != "", Zone: zone, Currency: x.Currency}
	day, err := date(x.Date)
	if err != nil || !q.Dates.Contains(day) {
		return Allotment{}, model.ErrInvalidTime
	}
	v.Announced = day
	v.ExDate, err = date(x.ExDate)
	if err != nil {
		return Allotment{}, model.ErrInvalidTime
	}
	for _, f := range []struct {
		raw  json.RawMessage
		dest **model.Decimal
	}{{x.AllotmentRatio, &v.Ratio}, {x.AllotmentPrice, &v.Price}, {x.AllotmentShares, &v.Issued}} {
		n, err := decimal(f.raw)
		if err != nil {
			return Allotment{}, err
		}
		if n != nil && n.Sign() < 0 {
			return Allotment{}, model.ErrData
		}
		*f.dest = n
	}
	if v.ExDate == "" && v.Ratio == nil && v.Price == nil && v.Issued == nil {
		return Allotment{}, model.ErrProtocol
	}
	return v, nil
}
