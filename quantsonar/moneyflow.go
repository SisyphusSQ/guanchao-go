package quantsonar

import (
	"context"
	"fmt"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// MoneyFlows 查询本人已获权的个股分档资金原报。
const MoneyFlows Product = "moneyflow"

// MoneyFlowQuery 只查本人已核实证券身份和人民币口径的一只股票、一个交易日。
type MoneyFlowQuery struct {
	ID           model.InstrumentID
	TradeDate    model.Date
	ConfirmedCNY bool
}

func (q MoneyFlowQuery) describe() (guanchao.Scope, error) {
	return metricScope(q.ID, q.TradeDate, q.ConfirmedCNY, "day")
}

// OrderBand 保留原始分档和买卖双方数值。按手、万元计。
// 缺列为 nil，显式 null 保留 Missing。来源未说明的阈值、方向判定及算法留空。
type OrderBand struct {
	Definition            flow.OrderDefinition
	BuyLots, SellLots     *model.Value
	BuyAmount, SellAmount *model.Value
}

// MoneyFlow 是日期级供应商估算。NetLots 和 NetAmount 是来源单列的净流入量和金额，
// 不能将任意几档差额相加代替它们。无原始披露时刻或修订编号。
type MoneyFlow struct {
	ID                 model.InstrumentID
	Symbol, Zone       string
	TradeDate          model.Date
	Bands              []OrderBand
	NetLots, NetAmount *model.Value
}

var moneyFlowEP = guanchao.NewEndpoint[MoneyFlowQuery, MoneyFlow]("flow.reported_security", MoneyFlowQuery.describe)

// MoneyFlowEndpoint 按小、中、大、特大四个来源标签返回。无筛选、跨日补齐或本地重分类。
func MoneyFlowEndpoint() *guanchao.Endpoint[MoneyFlowQuery, MoneyFlow] {
	ep := *moneyFlowEP
	return &ep
}

var orderFields = []metricSet{
	{model.UnitLot, "buy_sm_vol sell_sm_vol buy_md_vol sell_md_vol buy_lg_vol sell_lg_vol buy_elg_vol sell_elg_vol net_mf_vol"},
	{model.UnitTenThousand, "buy_sm_amount sell_sm_amount buy_md_amount sell_md_amount buy_lg_amount sell_lg_amount buy_elg_amount sell_elg_amount net_mf_amount"},
}

func fetchMoneyFlow(ctx context.Context, q MoneyFlowQuery, cursor string) (guanchao.Page[MoneyFlow], error) {
	var page guanchao.Page[MoneyFlow]
	s, _ := q.describe()
	raw, err := fetchMetrics(ctx, q.ID, s, cursor, "/v1/flows/moneyflow", "trade_date", 6000, orderFields)
	if err != nil {
		return page, err
	}
	out := &page.Result
	out.Meta, out.Completeness, out.Failures = raw.Result.Meta, raw.Result.Completeness, raw.Result.Failures
	fail := func(label string, kind model.ErrorKind, cause error) {
		out.Completeness = model.Partial
		out.Failures = append(out.Failures, model.Failure{Instrument: &q.ID, Object: label, Coverage: out.Meta.Coverage, Err: model.NewError(kind, cause)})
	}
	if len(raw.Result.Records) > 1 {
		fail("trade_date", model.ErrData, guanchao.ErrKeyConflict)
	}
	for i, rec := range raw.Result.Records {
		r := rec.Value
		value := func(key string, signed bool) *model.Value {
			v, ok := r.Fields[key]
			if !ok || v.Number == nil {
				fail(fmt.Sprintf("report.%d.%s", i+1, key), model.ErrNotCovered, nil)
				if !ok {
					return nil
				}
			} else if !signed && v.Number.Sign() < 0 {
				fail(fmt.Sprintf("report.%d.%s", i+1, key), model.ErrData, model.ErrInvalidValue)
				return nil
			}
			return &v
		}
		m := MoneyFlow{ID: r.ID, Symbol: r.Symbol, Zone: r.Zone, TradeDate: r.TradeDate, NetLots: value("net_mf_vol", true), NetAmount: value("net_mf_amount", true)}
		for _, band := range []string{"sm", "md", "lg", "elg"} {
			m.Bands = append(m.Bands, OrderBand{
				Definition: flow.OrderDefinition{Band: band, Kind: flow.Estimate, Currency: model.CurrencyCNY},
				BuyLots:    value("buy_"+band+"_vol", false), SellLots: value("sell_"+band+"_vol", false),
				BuyAmount: value("buy_"+band+"_amount", false), SellAmount: value("sell_"+band+"_amount", false),
			})
		}
		out.Records = append(out.Records, model.Record[MoneyFlow]{Value: m})
	}
	return page, nil
}
