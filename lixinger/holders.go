package lixinger

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// ShareholderNumbers 只取平台所列股东人数，不将人数强解为普通股证券账户户数。
	ShareholderNumbers Product = "shareholders-num"
	// MajorityShareholders 为前十大股东，分母是总股本。
	MajorityShareholders Product = "majority-shareholders"
	// UnrestrictedShareholders 为前十大流通股东，分母是流通 A 股。
	UnrestrictedShareholders Product = "nolimit-shareholders"
)

// HolderObservation 保存单个统计日和独立公告日。公告日为空时历史可见性未知。
type HolderObservation struct {
	ID        model.InstrumentID
	Zone      string
	Date      model.Date
	Announced model.Date `json:",omitempty"`
	Echoed    bool
}

// ShareholderNumber 的数值为来源 total，变化率和价格涨跌幅保持原数。
type ShareholderNumber struct {
	HolderObservation
	Total                   int64
	ChangeRate, PriceChange *model.Decimal
}

// HolderRow 保留一行原始持仓，不将名称或返回顺序视为稳定身份或名次。
// Table 区分持股比例分母。Shares 与 Denominator 均为股，Ratio 保留原报。
type HolderRow struct {
	HolderObservation
	Table                    Product
	Name, Property, Category string
	Shares                   model.Decimal
	Denominator, Ratio       *model.Decimal
}

func holderScope(q Query) (guanchao.Scope, error) {
	s, err := q.describe()
	s.Granularity = "report"
	return s, err
}

var (
	numbersEP = guanchao.NewEndpoint[Query, ShareholderNumber]("holder.reported_numbers", holderScope)
	majorEP   = guanchao.NewEndpoint[Query, HolderRow]("holder.reported_major", holderScope)
	freeEP    = guanchao.NewEndpoint[Query, HolderRow]("holder.reported_unrestricted", holderScope)
)

// ShareholderNumberEndpoint 查询来源股东人数序列。
func ShareholderNumberEndpoint() *guanchao.Endpoint[Query, ShareholderNumber] {
	ep := *numbersEP
	return &ep
}

// MajorityShareholderEndpoint 查询全部股份口径下的名单。
func MajorityShareholderEndpoint() *guanchao.Endpoint[Query, HolderRow] { ep := *majorEP; return &ep }

// UnrestrictedShareholderEndpoint 查询流通股东名单。
func UnrestrictedShareholderEndpoint() *guanchao.Endpoint[Query, HolderRow] {
	ep := *freeEP
	return &ep
}

type observation struct {
	StockCode, Date, DeclarationDate string
}

func (h observation) parse(q Query) (HolderObservation, error) {
	v := HolderObservation{ID: q.ID, Zone: zone, Echoed: h.StockCode != ""}
	if v.Echoed && h.StockCode != q.ID.Code {
		return v, model.ErrData
	}
	var err error
	if v.Date, err = date(h.Date); err != nil || !q.Dates.Contains(v.Date) {
		return v, model.ErrData
	}
	v.Announced, err = date(h.DeclarationDate)
	if err == nil && v.Announced != "" && v.Announced < v.Date {
		return v, model.ErrInvalidTime
	}
	return v, err
}

func fetchNumbers(ctx context.Context, q Query, cursor string) (guanchao.Page[ShareholderNumber], error) {
	return rows(ctx, ShareholderNumbers, q, cursor, func(raw json.RawMessage) (ShareholderNumber, error) {
		var h struct {
			observation
			Total, ShareholdersNumberChangeRate, SPC json.RawMessage
		}
		var v ShareholderNumber
		if strictjson.DecodeExtensible(raw, &h) != nil {
			return v, model.ErrProtocol
		}
		var err error
		if v.HolderObservation, err = h.parse(q); err != nil {
			return v, err
		}
		n, err := decimal(h.Total)
		if err != nil || n == nil {
			return v, model.ErrProtocol
		}
		r := n.Rat()
		if n.Sign() < 0 || !r.IsInt() || !r.Num().IsInt64() {
			return v, model.ErrData
		}
		v.Total = r.Num().Int64()
		if v.ChangeRate, err = decimal(h.ShareholdersNumberChangeRate); err != nil {
			return v, err
		}
		v.PriceChange, err = decimal(h.SPC)
		return v, err
	})
}

func fetchList(p Product) func(context.Context, Query, string) (guanchao.Page[HolderRow], error) {
	return func(ctx context.Context, q Query, cursor string) (guanchao.Page[HolderRow], error) {
		return rows(ctx, p, q, cursor, func(raw json.RawMessage) (HolderRow, error) {
			return q.position(raw, p)
		})
	}
}

func (q Query) position(raw json.RawMessage, p Product) (HolderRow, error) {
	var h struct {
		observation
		Name, Property, ShareholderCategory                  string
		Holdings, Capitalization, ProportionOfCapitalization json.RawMessage
		OutstandingSharesA, ProportionOfOutstandingSharesA   json.RawMessage
	}
	var v HolderRow
	if strictjson.DecodeExtensible(raw, &h) != nil || strings.TrimSpace(h.Name) == "" {
		return v, model.ErrProtocol
	}
	v.Name, v.Property, v.Category, v.Table = h.Name, h.Property, h.ShareholderCategory, p
	var err error
	if v.HolderObservation, err = h.parse(q); err != nil {
		return v, err
	}
	n, err := decimal(h.Holdings)
	if err != nil || n == nil {
		return v, model.ErrProtocol
	}
	if n.Sign() < 0 || !n.Rat().IsInt() {
		return v, model.ErrData
	}
	v.Shares = *n
	basis, ratio := h.Capitalization, h.ProportionOfCapitalization
	if p == UnrestrictedShareholders {
		basis, ratio = h.OutstandingSharesA, h.ProportionOfOutstandingSharesA
	}
	if v.Denominator, err = decimal(basis); err != nil {
		return v, err
	}
	if d := v.Denominator; d != nil && (d.Sign() <= 0 || !d.Rat().IsInt() || n.Cmp(*d) > 0) {
		return v, model.ErrData
	}
	v.Ratio, err = decimal(ratio)
	if v.Ratio != nil && v.Ratio.Sign() < 0 {
		return v, model.ErrData
	}
	return v, err
}
