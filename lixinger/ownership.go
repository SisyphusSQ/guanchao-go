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
	// MajorChanges 对应大股东增减持，含可能由平台计算的平均价格。
	MajorChanges Product = "major-shareholders-shares-change"
	// ExecutiveChanges 对应高管及关联持股人的变动。
	ExecutiveChanges Product = "senior-executive-shares-change"
	// SharePledges 对应个人或企业的股票质押记录，含原报解押信息。
	SharePledges Product = "pledge"
)

// OwnershipRow 的 Date 仅为来源数据日。缺少独立披露时间时，不能作历史可知性回查。
type OwnershipRow struct {
	ID      model.InstrumentID
	Product Product
	Zone    string
	Date    model.Date
	Echoed  bool
}

// ShareChange 保留来源所列主体和变动符号。数量及金额不在此处归一。
// 大股东与高管资料可能对应同一笔变动，不能按相同名称或数量直接合并。
type ShareChange struct {
	OwnershipRow
	Shareholder, Executive, Duty, Relationship     string
	StockType, Reason                              string
	Before, Changed, After                         *model.Decimal
	ChangeRatio, AfterRatio                        *model.Decimal
	PriceFloor, PriceCeiling, AveragePrice, Amount *model.Decimal
}

// SharePledge 区分原质押、合同结束与实际解除。Repurchase 为质押式回购标志，
// 不代表公司回购股份。累计比例按总股本口径保存，不推断合同余额。
type SharePledge struct {
	OwnershipRow
	Pledgor, Pledgee, Matters, Nature        string
	Start, End, Discharged                   model.Date `json:",omitempty"`
	Explanation                              string
	Amount, Released, Ratio, CumulativeRatio *model.Decimal
	Repurchase                               *bool
}

var (
	majorChangesEP     = guanchao.NewEndpoint[Query, ShareChange]("equity.reported_major_changes", Query.describe)
	executiveChangesEP = guanchao.NewEndpoint[Query, ShareChange]("equity.reported_executive_changes", Query.describe)
	pledgesEP          = guanchao.NewEndpoint[Query, SharePledge]("equity.reported_pledges", Query.describe)
)

// MajorChangeEndpoint 查询大股东增减持原报。
func MajorChangeEndpoint() *guanchao.Endpoint[Query, ShareChange] { ep := *majorChangesEP; return &ep }

// ExecutiveChangeEndpoint 查询高管及关联持有人变动原报。
func ExecutiveChangeEndpoint() *guanchao.Endpoint[Query, ShareChange] {
	ep := *executiveChangesEP
	return &ep
}

// SharePledgeEndpoint 查询股权质押原报。
func SharePledgeEndpoint() *guanchao.Endpoint[Query, SharePledge] { ep := *pledgesEP; return &ep }

type ownershipHeader struct{ StockCode, Date string }

func (h ownershipHeader) parse(q Query, p Product) (OwnershipRow, error) {
	d, err := date(h.Date)
	if err != nil || !q.Dates.Contains(d) || h.StockCode != "" && h.StockCode != q.ID.Code {
		return OwnershipRow{}, model.ErrData
	}
	return OwnershipRow{ID: q.ID, Product: p, Zone: zone, Date: d, Echoed: h.StockCode != ""}, nil
}

func fetchChanges(p Product) func(context.Context, Query, string) (guanchao.Page[ShareChange], error) {
	return func(ctx context.Context, q Query, cursor string) (guanchao.Page[ShareChange], error) {
		return rows(ctx, p, q, cursor, func(raw json.RawMessage) (ShareChange, error) { return q.change(raw, p) })
	}
}

func (q Query) change(raw json.RawMessage, p Product) (ShareChange, error) {
	var r struct {
		ownershipHeader
		ShareholderName, ExecutiveName, Duty, RelationBetweenES, StockType                                          string
		ChangeReason, AvgPrice, SharesChangeAmount                                                                  json.RawMessage
		ChangeQuantity, SharesChangeRatio, PriceFloor, PriceCeiling, QuantityHeldAfterChange, SharesHeldAfterChange json.RawMessage
		BeforeChangeShares, ChangedShares, AfterChangeShares, ChangedSharesForCapitalizationProportion              json.RawMessage
	}
	var v ShareChange
	if strictjson.DecodeExtensible(raw, &r) != nil || strings.TrimSpace(r.ShareholderName) == "" {
		return v, model.ErrProtocol
	}
	var err error
	if v.OwnershipRow, err = r.parse(q, p); err != nil {
		return v, err
	}
	v.Shareholder = r.ShareholderName
	changed, after, ratio := r.ChangeQuantity, r.QuantityHeldAfterChange, r.SharesChangeRatio
	if p == ExecutiveChanges {
		changed, after, ratio = r.ChangedShares, r.AfterChangeShares, r.ChangedSharesForCapitalizationProportion
		v.Executive, v.Duty, v.Relationship, v.StockType = r.ExecutiveName, r.Duty, r.RelationBetweenES, r.StockType
		// 接口表列 number，公开示例是字符串。保留两种原始标记，不生成枚举。
		if x := r.ChangeReason; len(x) > 0 && string(x) != "null" {
			if x[0] == '"' {
				if json.Unmarshal(x, &v.Reason) != nil {
					return v, model.ErrProtocol
				}
			} else if _, err := decimal(x); err != nil {
				return v, err
			} else {
				v.Reason = string(x)
			}
		}
		if v.Before, err = decimal(r.BeforeChangeShares); err != nil {
			return v, err
		}
	} else {
		if v.PriceFloor, err = decimal(r.PriceFloor); err != nil {
			return v, err
		}
		if v.PriceCeiling, err = decimal(r.PriceCeiling); err != nil {
			return v, err
		}
		if v.AfterRatio, err = decimal(r.SharesHeldAfterChange); err != nil {
			return v, err
		}
	}
	if v.Changed, err = decimal(changed); err != nil {
		return v, err
	}
	if v.Changed == nil {
		return v, model.ErrProtocol
	}
	if v.After, err = decimal(after); err != nil {
		return v, err
	}
	if v.ChangeRatio, err = decimal(ratio); err != nil {
		return v, err
	}
	if v.AveragePrice, err = decimal(r.AvgPrice); err != nil {
		return v, err
	}
	if v.Amount, err = decimal(r.SharesChangeAmount); err != nil {
		return v, err
	}
	if v.PriceFloor != nil && v.PriceCeiling != nil && v.PriceFloor.Cmp(*v.PriceCeiling) > 0 {
		return v, model.ErrData
	}
	for _, x := range []*model.Decimal{v.Before, v.After, v.AfterRatio, v.PriceFloor, v.PriceCeiling, v.AveragePrice} {
		if x != nil && x.Sign() < 0 {
			return v, model.ErrData
		}
	}
	return v, nil
}

func fetchPledges(ctx context.Context, q Query, cursor string) (guanchao.Page[SharePledge], error) {
	return rows(ctx, SharePledges, q, cursor, q.pledge)
}

func (q Query) pledge(raw json.RawMessage) (SharePledge, error) {
	var r struct {
		ownershipHeader
		Pledgor, Pledgee, PledgeMatters, PledgeSharesNature, PledgeDischargeExplanation                              string
		PledgeStartDate, PledgeEndDate, PledgeDischargeDate                                                          string
		PledgeAmount, PledgeDischargeAmount, PledgePercentageOfTotalEquity, AccumulatedPledgePercentageOfTotalEquity json.RawMessage
		IsPledgeRepurchaseTransactions                                                                               *bool
	}
	var v SharePledge
	if strictjson.DecodeExtensible(raw, &r) != nil || strings.TrimSpace(r.Pledgor) == "" {
		return v, model.ErrProtocol
	}
	var err error
	if v.OwnershipRow, err = r.parse(q, SharePledges); err != nil {
		return v, err
	}
	v.Pledgor, v.Pledgee, v.Matters, v.Nature = r.Pledgor, r.Pledgee, r.PledgeMatters, r.PledgeSharesNature
	v.Repurchase, v.Explanation = r.IsPledgeRepurchaseTransactions, r.PledgeDischargeExplanation
	if v.Start, err = date(r.PledgeStartDate); err != nil {
		return v, err
	}
	if v.End, err = date(r.PledgeEndDate); err != nil {
		return v, err
	}
	if v.Discharged, err = date(r.PledgeDischargeDate); err != nil {
		return v, err
	}
	if v.End != "" && v.End < v.Start || v.Discharged != "" && v.Discharged < v.Start {
		return v, model.ErrInvalidTime
	}
	for _, f := range []struct {
		raw json.RawMessage
		dst **model.Decimal
	}{
		{r.PledgeAmount, &v.Amount}, {r.PledgeDischargeAmount, &v.Released}, {r.PledgePercentageOfTotalEquity, &v.Ratio}, {r.AccumulatedPledgePercentageOfTotalEquity, &v.CumulativeRatio},
	} {
		n, err := decimal(f.raw)
		if err != nil {
			return v, err
		}
		if n != nil && n.Sign() < 0 {
			return v, model.ErrData
		}
		*f.dst = n
	}
	return v, nil
}
