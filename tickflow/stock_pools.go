package tickflow

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/stocklist"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// StockPool 是 TickFlow 采集时返回的标的池。ID 保留完整来源编号，名称不唯一。
// SymbolCount 为来源声明数。目录不取 Members，详情中的空切片才表示取得空列表。
// 上市状态、历史生效日及行业上下级关系都须另核。
type StockPool struct {
	ID, Name, Description string
	SymbolCount           int
	Members               []model.InstrumentID
}

var stockPoolID = regexp.MustCompile(`^CN_Equity_(A(_Expired)?|SW[123]_[0-9]+)$`)

var poolScope = guanchao.Scope{Market: model.MarketCN, Asset: model.AssetStock, Granularity: "snapshot"}
var stockPools = guanchao.NewEndpoint[struct{}, StockPool]("security.stock_pools", func(struct{}) (guanchao.Scope, error) {
	return poolScope, nil
})
var stockPoolMembers = guanchao.NewEndpoint[[]string, StockPool]("security.stock_pool_members", func(ids []string) (guanchao.Scope, error) {
	if len(ids) == 0 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !stockPoolID.MatchString(id) || len(id) > 64 || seen[id] {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		seen[id] = true
	}
	return poolScope, nil
})

// StockPoolsEndpoint 查询来源的沪深北 A 股、沪深退市 A 股和申万行业标的池目录。
func StockPoolsEndpoint() *guanchao.Endpoint[struct{}, StockPool] {
	ep := *stockPools
	return &ep
}

// StockPoolMembersEndpoint 仅按显式指定的池 ID 批量读取成员。结果按请求顺序排列。
func StockPoolMembersEndpoint() *guanchao.Endpoint[[]string, StockPool] {
	ep := *stockPoolMembers
	return &ep
}

// NewStockPoolClient 使用免注册研究服务，目录和详情共用一个客户端的请求预算。
func NewStockPoolClient(cfg security.StockListConfig, options ...guanchao.Option) (*guanchao.Client, error) {
	c, err := httpClient(cfg.Transport, cfg.Policy, cfg.Diagnose, options)
	if err != nil {
		return nil, err
	}
	const env = guanchao.Local | guanchao.Server | guanchao.Scheduled
	list := func(ctx context.Context, _ struct{}, cursor string) (guanchao.Page[StockPool], error) {
		return readStockPools(ctx, nil, cursor)
	}
	if err := guanchao.RegisterFor(c, stockPools, Source, model.MethodOnline, []guanchao.Scope{poolScope},
		builtin.Bind(Source, model.MethodOnline, list), env); err != nil {
		return nil, err
	}
	if err := guanchao.RegisterFor(c, stockPoolMembers, Source, model.MethodOnline, []guanchao.Scope{poolScope},
		builtin.Bind(Source, model.MethodOnline, readStockPools), env); err != nil {
		return nil, err
	}
	return c, nil
}

type poolWire struct {
	ID, Name, Description, Region, Category string
	Count                                   *int `json:"symbol_count"`
	Symbols                                 []string
}

func readStockPools(ctx context.Context, ids []string, cursor string) (guanchao.Page[StockPool], error) {
	var page guanchao.Page[StockPool]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	req := guanchao.HTTPRequest{Method: http.MethodGet, URL: origin + "/v1/universes"}
	if ids != nil {
		req.Method = http.MethodPost
		req.URL += "/batch"
		req.ContentType = "application/json"
		req.Body, _ = json.Marshal(map[string][]string{"ids": ids})
	}
	response, err := guanchao.DoHTTP(ctx, req)
	if err != nil {
		return stocklist.FailedPage[StockPool](Source, "response", err)
	}
	at, err := quotereport.Received(response)
	if err != nil {
		return stocklist.FailedPage[StockPool](Source, "response", err)
	}
	r := &page.Result
	r.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw,
		Coverage: model.Coverage{Market: model.MarketCN}, Precision: model.PrecisionUnknown, Collected: &at}
	fail := func(id string, kind model.ErrorKind, cause error) {
		r.Failures = append(r.Failures, model.Failure{Coverage: r.Meta.Coverage, Object: id, Err: model.NewError(kind, cause)})
	}

	// 目录按原顺序选取。详情按请求原码取值，不依赖 JSON 对象顺序。
	detail := ids != nil
	var data map[string]json.RawMessage
	if detail {
		var batch struct{ Data map[string]json.RawMessage }
		if strictjson.DecodeExtensible(response.Body, &batch) != nil || batch.Data == nil {
			return stocklist.FailedPage[StockPool](Source, "response", model.ErrProtocol)
		}
		data = batch.Data
	} else {
		var list struct{ Data []json.RawMessage }
		if strictjson.DecodeExtensible(response.Body, &list) != nil || list.Data == nil {
			return stocklist.FailedPage[StockPool](Source, "response", model.ErrProtocol)
		}
		data = make(map[string]json.RawMessage)
		for _, row := range list.Data {
			var entry struct{ ID string }
			if json.Unmarshal(row, &entry) != nil || entry.ID == "" {
				fail("pool", model.ErrProtocol, nil)
				continue
			}
			if !stockPoolID.MatchString(entry.ID) || len(entry.ID) > 64 {
				continue
			}
			if _, ok := data[entry.ID]; ok {
				data[entry.ID] = nil
				continue
			}
			data[entry.ID] = row
			ids = append(ids, entry.ID)
		}
	}
	for _, id := range ids {
		raw, ok := data[id]
		delete(data, id)
		var row poolWire
		switch {
		case !ok:
			fail(id, model.ErrNotCovered, nil)
			continue
		case raw == nil:
			fail(id, model.ErrData, guanchao.ErrKeyConflict)
			continue
		case json.Unmarshal(raw, &row) != nil || row.ID != id || row.Region != "CN" || row.Category != "equity" ||
			strings.TrimSpace(row.Name) == "" || row.Count == nil || *row.Count < 0:
			fail(id, model.ErrProtocol, nil)
			continue
		}
		p := StockPool{ID: id, Name: row.Name, Description: row.Description, SymbolCount: *row.Count}
		if detail {
			switch {
			case row.Symbols == nil:
				fail(id, model.ErrNotCovered, nil)
			case len(row.Symbols) < p.SymbolCount:
				fail(id, model.ErrNotCovered, guanchao.ErrTruncated)
			case len(row.Symbols) > p.SymbolCount:
				fail(id, model.ErrProtocol, nil)
			}
			p.Members = poolInstruments(row.Symbols, id, fail)
		}
		r.Records = append(r.Records, model.Record[StockPool]{Value: p})
	}
	if len(data) != 0 {
		fail("unrequested", model.ErrProtocol, nil)
	}
	switch {
	case len(r.Failures) == 0 && len(r.Records) == 0:
		r.Completeness = model.NotCovered
	case len(r.Failures) == 0:
		r.Completeness = model.Complete
	case len(r.Records) == 0:
		r.Completeness = model.Failed
	default:
		r.Completeness = model.Partial
	}
	return page, nil
}

func poolInstruments(symbols []string, pool string, fail func(string, model.ErrorKind, error)) []model.InstrumentID {
	if symbols == nil {
		return nil
	}
	members := make([]model.InstrumentID, 0, len(symbols))
	seen := make(map[string]int, len(symbols))
	for _, symbol := range symbols {
		code, exchange, _ := strings.Cut(symbol, ".")
		id, err := stocklist.ID(symbol, exchange, code)
		if err != nil || pool == "CN_Equity_A_Expired" && id.Venue == model.VenueBJSE {
			fail(pool, model.ErrData, model.ErrInvalidInstrumentID)
			continue
		}
		if i, ok := seen[symbol]; ok {
			members[i] = model.InstrumentID{}
			fail(pool, model.ErrData, guanchao.ErrKeyConflict)
			continue
		}
		seen[symbol] = len(members)
		members = append(members, id)
	}
	return slices.DeleteFunc(members, func(id model.InstrumentID) bool { return id.Code == "" })
}
