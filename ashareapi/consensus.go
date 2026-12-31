package ashareapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// StockConsensus 为专业档的供应商一致预期原报，不含逐篇研报或历史截面。
const StockConsensus Product = "stock_consensus"

// ErrConsensusBasis 指统计时点、窗口、样本和计量依据不足，不能作可比的历史汇总。
var ErrConsensusBasis = errors.New("ashareapi: unverified consensus basis")

// ConsensusPeriod 按来源保留目标期标签和各项原数。未报告的数值为 nil。
// RawInstitutionCount 仅供核查历史显示值，不可当作有效样本数。
type ConsensusPeriod struct {
	Label                                                         string
	EPS, Revenue, NetProfit, PE, PB, PS, RevenueYoY, NetProfitYoY *model.Decimal
	RawInstitutionCount                                           *string
}

// ConsensusSnapshot 是请求当次返回的单券供应商一致预期。
// TargetPrice 未指明对应年度。Received 是采集时刻，不能用于历史可见性回放。
type ConsensusSnapshot struct {
	AccountDelivery
	ID          model.InstrumentID
	Echoed      bool
	TargetPrice *model.Decimal
	Periods     []ConsensusPeriod
}

var consensusEP = guanchao.NewEndpoint[model.InstrumentID, ConsensusSnapshot]("research.reported_consensus", func(id model.InstrumentID) (guanchao.Scope, error) {
	if !ashare.InSHSZRange(id) {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	return guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: "snapshot"}, nil
})

// ConsensusEndpoint 按已核实的沪深单只 A 股查询，保留与单机构预测的区别。
func ConsensusEndpoint() *guanchao.Endpoint[model.InstrumentID, ConsensusSnapshot] {
	ep := *consensusEP
	return &ep
}

func (a *account) registerConsensus(c *guanchao.Client) error {
	var scopes []guanchao.Scope
	for _, v := range []model.Venue{model.VenueXSHG, model.VenueXSHE} {
		scopes = append(scopes, guanchao.Scope{Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Granularity: "snapshot"})
	}
	return guanchao.RegisterFor(c, ConsensusEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, a.consensus), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func (a *account) consensus(ctx context.Context, id model.InstrumentID, cursor string) (guanchao.Page[ConsensusSnapshot], error) {
	var page guanchao.Page[ConsensusSnapshot]
	if cursor != "" {
		return page, guanchao.ErrCursor
	}
	code := stockCode(id)
	raw, err := a.read(ctx, "consensus", url.Values{"codes": {code}})
	if err != nil {
		return page, err
	}
	out := &page.Result
	out.Meta = reportMeta(raw)
	fail := func(object string, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, model.Failure{Object: object, Instrument: &id, Coverage: out.Meta.Coverage, Err: model.NewError(kind, cause)})
	}
	if raw.limited() {
		fail("rate", model.ErrRateLimited, nil)
	}
	if raw.Degraded || raw.ServiceStale {
		fail("cache", model.ErrNotCovered, nil)
	}
	var data struct {
		Data []struct {
			Code, Symbol, Reason string
			OK                   *bool
			TargetPrice          json.RawMessage
			Data                 []json.RawMessage
		}
	}
	out.Completeness = model.Failed
	if json.Unmarshal(raw.Data, &data) != nil || len(data.Data) > 1 {
		fail("stock", model.ErrProtocol, nil)
		return page, nil
	}
	if len(data.Data) == 0 {
		fail("stock", model.ErrNotCovered, nil)
		return page, nil
	}
	s := data.Data[0]
	if s.Code != "" && s.Code != code || s.Symbol != "" && s.Symbol != code || s.OK == nil {
		fail("stock", model.ErrProtocol, nil)
		return page, nil
	}
	if s.Reason == "rate_limited" || s.Reason == "upstream_rate_limited" {
		fail("stock.rate", model.ErrRateLimited, nil)
	}
	if !*s.OK {
		fail("stock", model.ErrNotCovered, nil)
		return page, nil
	}
	v := ConsensusSnapshot{ID: id, Echoed: s.Code != "" || s.Symbol != "", AccountDelivery: raw.AccountDelivery}
	if target, err := rawNumber(s.TargetPrice); err == nil {
		v.TargetPrice = target
	} else {
		fail("target", err.Kind, err)
	}
	for i, r := range s.Data {
		p, err := consensusPeriod(r)
		if err != nil {
			fail(fmt.Sprintf("period.%d", i+1), model.ErrProtocol, err)
			continue
		}
		v.Periods = append(v.Periods, p)
	}
	if len(s.Data) == 0 {
		fail("periods", model.ErrNotCovered, nil)
	}
	if len(v.Periods) > 0 || v.TargetPrice != nil {
		out.Records = []model.Record[ConsensusSnapshot]{{Value: v}}
		fail("basis", model.ErrNotCovered, ErrConsensusBasis)
		out.Completeness = model.Partial
	}
	return page, nil
}

func consensusPeriod(raw json.RawMessage) (ConsensusPeriod, error) {
	var p ConsensusPeriod
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || json.Unmarshal(fields["year"], &p.Label) != nil || strings.TrimSpace(p.Label) == "" {
		return p, model.ErrProtocol
	}
	if x := fields["institutionCnt"]; len(x) > 0 && json.Unmarshal(x, &p.RawInstitutionCount) != nil {
		return p, model.ErrProtocol
	}
	for k, dst := range map[string]**model.Decimal{
		"eps": &p.EPS, "revenue": &p.Revenue, "netProfit": &p.NetProfit, "pe": &p.PE, "pb": &p.PB, "ps": &p.PS,
		"revenueYoy": &p.RevenueYoY, "netProfitYoy": &p.NetProfitYoY,
	} {
		n, err := rawNumber(fields[k])
		if err != nil && !errors.Is(err, model.ErrNotCovered) {
			return p, err
		}
		*dst = n
	}
	return p, nil
}
