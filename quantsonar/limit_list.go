package quantsonar

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// LimitLists 是本人已获权的单日涨跌停或炸板来源榜单，不包含实时整池。
const LimitLists Product = "limit_list"

// LimitType 是供应商的榜别，不作为本地限价或封板结论。
type LimitType string

const (
	LimitUp     LimitType = "U" // 涨停榜。
	LimitDown   LimitType = "D" // 跌停榜。
	LimitBroken LimitType = "Z" // 炸板榜。
)

// LimitListQuery 查询已获权的整个指定日榜。ConfirmedCNY 要求已核实
// 该产品适用的人民币股票计量口径，不由证券代码推断。
type LimitListQuery struct {
	Day          model.Date
	Type         LimitType
	ConfirmedCNY bool
}

// LimitEntry 是供应商的一个日期级成员。交易日和收包时刻均不能代表发布时刻。
// 首末时间为未补日期或精度的原文，千元与万元有独立单位，缺列为 nil。
type LimitEntry struct {
	ID                                    model.InstrumentID
	Day                                   model.Date
	Type                                  LimitType
	Symbol, Zone, Name, Industry          string
	Close, ChangePercent, TurnoverPercent *model.Value
	Amount, LimitAmount, OrderAmount      *model.Value
	FloatValue, TotalValue                *model.Value
	FirstTime, LastTime                   string
	OpenCount                             *int
}

// ErrLimitCoverage 表示来源未给出完整分母、版本或榜单定义的核对证据。
var ErrLimitCoverage = errors.New("quantsonar: unverified limit list coverage")

func limitScope() guanchao.Scope {
	return guanchao.Scope{Market: model.MarketCN, Asset: model.AssetStock, Granularity: "day"}
}

func (q LimitListQuery) describe() (guanchao.Scope, error) {
	if q.Day.Validate() != nil || !q.ConfirmedCNY || q.Type != LimitUp && q.Type != LimitDown && q.Type != LimitBroken {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	today, err := model.DateAt(time.Now(), "Asia/Shanghai")
	if err != nil || q.Day > today {
		return guanchao.Scope{}, model.ErrNotCovered
	}
	sc := limitScope()
	sc.Dates = &model.DateRange{Start: q.Day, End: q.Day}
	return sc, nil
}

var limitListEP = guanchao.NewEndpoint[LimitListQuery, LimitEntry]("stock.reported_limit_list", LimitListQuery.describe)

// LimitListEndpoint 读取一日一种榜单，不从明细推定涨跌停全量。
func LimitListEndpoint() *guanchao.Endpoint[LimitListQuery, LimitEntry] {
	ep := *limitListEP
	return &ep
}

func registerLimitList(c *guanchao.Client) error {
	return guanchao.RegisterFor(c, LimitListEndpoint(), Source, model.MethodOnline, []guanchao.Scope{limitScope()}, builtin.Bind(Source, model.MethodOnline, fetchLimitList), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func fetchLimitList(ctx context.Context, q LimitListQuery, cursor string) (guanchao.Page[LimitEntry], error) {
	if cursor != "" {
		return guanchao.Page[LimitEntry]{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	args := url.Values{"trade_date": {strings.ReplaceAll(string(q.Day), "-", "")}, "limit_type": {string(q.Type)}}
	cov := model.Coverage{Market: model.MarketCN, Dates: &model.DateRange{Start: q.Day, End: q.Day}}
	meta := model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: cov}
	page, err := rows(ctx, "/v1/market/limit-list", args, meta, 6000, q.parse)
	out := &page.Result
	if err != nil || len(out.Records) == 0 {
		return page, err
	}
	out.Completeness = model.Partial
	out.Failures = append(out.Failures, model.Failure{Coverage: cov, Object: "pool", Err: model.NewError(model.ErrNotCovered, ErrLimitCoverage)})
	seen := map[model.InstrumentID]bool{}
	for _, r := range out.Records {
		v := r.Value
		if seen[v.ID] {
			out.Failures = append(out.Failures, model.Failure{Instrument: &v.ID, Coverage: cov, Object: "symbol", Err: model.NewError(model.ErrData, guanchao.ErrKeyConflict)})
		}
		seen[v.ID] = true
		if v.Close == nil || v.Close.Number == nil || v.Close.Number.Sign() == 0 {
			out.Failures = append(out.Failures, model.Failure{Instrument: &v.ID, Coverage: cov, Object: "close", Err: model.NewError(model.ErrNotCovered, nil)})
		}
	}
	return page, nil
}

func (q LimitListQuery) parse(raw json.RawMessage) (LimitEntry, error) {
	var v LimitEntry
	var w struct {
		Symbol, Name, Industry string
		Type                   LimitType `json:"limit"`
		Day                    string    `json:"trade_date"`
		First                  string    `json:"first_time"`
		Last                   string    `json:"last_time"`
		Opens                  *int      `json:"open_times"`
		Close, Amount          json.RawMessage
		Percent                json.RawMessage `json:"pct_chg"`
		Turnover               json.RawMessage `json:"turnover_ratio"`
		LimitAmount            json.RawMessage `json:"limit_amount"`
		OrderAmount            json.RawMessage `json:"fd_amount"`
		Float                  json.RawMessage `json:"float_mv"`
		Total                  json.RawMessage `json:"total_mv"`
	}
	if strictjson.DecodeExtensible(raw, &w) != nil || w.Type != q.Type || w.Day != strings.ReplaceAll(string(q.Day), "-", "") {
		return v, model.ErrProtocol
	}
	id, err := stockID(w.Symbol)
	if err != nil {
		return v, model.ErrProtocol
	}
	if w.Opens != nil && *w.Opens < 0 {
		return v, model.ErrData
	}
	v = LimitEntry{ID: id, Day: q.Day, Type: w.Type, Symbol: w.Symbol, Zone: "Asia/Shanghai", Name: w.Name, Industry: w.Industry, FirstTime: w.First, LastTime: w.Last, OpenCount: w.Opens}
	for _, f := range []struct {
		raw  json.RawMessage
		unit model.Unit
		dst  **model.Value
	}{
		{w.Close, model.UnitCurrency, &v.Close}, {w.Percent, model.UnitPercent, &v.ChangePercent}, {w.Turnover, model.UnitPercent, &v.TurnoverPercent},
		{w.Amount, model.UnitThousand, &v.Amount}, {w.LimitAmount, model.UnitThousand, &v.LimitAmount}, {w.OrderAmount, model.UnitThousand, &v.OrderAmount},
		{w.Float, model.UnitTenThousand, &v.FloatValue}, {w.Total, model.UnitTenThousand, &v.TotalValue},
	} {
		if f.raw == nil {
			continue
		}
		currency := model.CurrencyCNY
		if f.unit == model.UnitPercent {
			currency = ""
		}
		value, e := number(f.raw, f.unit, currency)
		if e != nil {
			return LimitEntry{}, e
		}
		if f.dst != &v.ChangePercent && value.Number != nil && value.Number.Sign() < 0 {
			return LimitEntry{}, model.ErrData
		}
		*f.dst = &value
	}
	return v, nil
}
