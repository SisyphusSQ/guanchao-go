package quantsonar

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/stocklist"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/sector"
)

// IndustryQuery 指定一只股票，或用 All 明确请求来源当前返回的一页。
// Code 可选，在本地匹配任一级行业代码。不会按代码前缀猜测层级。
type IndustryQuery struct {
	ID   model.InstrumentID
	All  bool
	Code string
}

// Industry 保存 QuantSonar 的一条当前申万行业归属，Nodes 由一级至三级。
// 来源不报版本、观察日或生效日，Key.Version 留空，不能据此生成历史档案。
type Industry struct {
	ID           model.InstrumentID
	Symbol, Name string
	Key          sector.Key
	Nodes        [3]sector.Node
}

// ErrUnverifiedIndustries 表示整页接口无市场总数，不能证实全市场或行业成员齐全。
var ErrUnverifiedIndustries = errors.New("quantsonar: industry population unconfirmed")

func (q IndustryQuery) describe() (guanchao.Scope, error) {
	scope := guanchao.Scope{Market: model.MarketCN, Asset: model.AssetStock, Granularity: "snapshot"}
	if strings.TrimSpace(q.Code) != q.Code || q.All && q.ID != (model.InstrumentID{}) {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if !q.All {
		if _, err := symbol(q.ID); err != nil {
			return guanchao.Scope{}, err
		}
		scope.Venue = q.ID.Venue
	}
	return scope, nil
}

var industryEndpoint = guanchao.NewEndpoint[IndustryQuery, Industry]("sector.industries", IndustryQuery.describe)

// IndustryEndpoint 返回当前申万行业的证券及成员查询端点。
func IndustryEndpoint() *guanchao.Endpoint[IndustryQuery, Industry] {
	ep := *industryEndpoint
	return &ep
}

func registerIndustries(c *guanchao.Client) error {
	var scopes []guanchao.Scope
	for _, v := range []model.Venue{"", model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		scopes = append(scopes, guanchao.Scope{Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Granularity: "snapshot"})
	}
	return guanchao.RegisterFor(c, IndustryEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, fetchIndustries), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func fetchIndustries(ctx context.Context, q IndustryQuery, cursor string) (guanchao.Page[Industry], error) {
	if cursor != "" {
		return guanchao.Page[Industry]{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	args := url.Values{}
	if !q.All {
		sym, _ := symbol(q.ID)
		args.Set("symbol", sym)
	}
	meta := model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionUnknown, Coverage: model.Coverage{Market: model.MarketCN}}
	page, err := rows(ctx, "/v1/reference/industries", args, meta, 6000, q.parse)
	if err == nil && len(page.Result.Records) > 0 {
		q.filter(&page.Result)
	}
	return page, err
}

func stockID(sym string) (model.InstrumentID, error) {
	code, exchange, _ := strings.Cut(sym, ".")
	id, err := stocklist.ID(sym, exchange, code)
	if err == nil {
		_, err = symbol(id)
	}
	return id, err
}

func (q IndustryQuery) parse(raw json.RawMessage) (Industry, error) {
	var r struct {
		Symbol, Name string
		First        string `json:"l1_code"`
		FirstName    string `json:"l1_name"`
		Second       string `json:"l2_code"`
		SecondName   string `json:"l2_name"`
		Third        string `json:"l3_code"`
		ThirdName    string `json:"l3_name"`
	}
	var v Industry
	if strictjson.DecodeExtensible(raw, &r) != nil {
		return v, model.ErrProtocol
	}
	id, err := stockID(r.Symbol)
	if err != nil || !q.All && id != q.ID {
		return v, model.ErrProtocol
	}
	v.ID, v.Symbol, v.Name = id, r.Symbol, r.Name
	v.Key = sector.Key{Market: model.MarketCN, System: "申万", Kind: sector.Industry}
	v.Nodes = [3]sector.Node{
		{Level: 1, Code: r.First, Name: r.FirstName},
		{Level: 2, Code: r.Second, Name: r.SecondName, Parent: r.First},
		{Level: 3, Code: r.Third, Name: r.ThirdName, Parent: r.Second},
	}
	for _, n := range v.Nodes {
		if n.Code == "" || strings.TrimSpace(n.Code) != n.Code {
			return Industry{}, model.ErrData
		}
	}
	return v, nil
}

// 先检查本次返回内的互斥及父子关系，再筛选行业，防止另一条冲突路径被条件隐藏。
func (q IndustryQuery) filter(out *model.Result[Industry]) {
	seen := map[model.InstrumentID]int{}
	nodes := map[string]sector.Node{}
	conflict := map[string]bool{}
	for _, row := range out.Records {
		seen[row.Value.ID]++
		for _, n := range row.Value.Nodes {
			old, ok := nodes[n.Code]
			if ok && (old.Level != n.Level || old.Parent != n.Parent || old.Name != "" && n.Name != "" && old.Name != n.Name) {
				conflict[n.Code] = true
			}
			if !ok || old.Name == "" {
				nodes[n.Code] = n
			}
		}
	}
	keep := out.Records[:0]
	for _, row := range out.Records {
		id := row.Value.ID
		match := q.Code == ""
		var problem error
		for _, n := range row.Value.Nodes {
			if conflict[n.Code] {
				problem = model.ErrVersionConflict
			}
			match = match || q.Code == n.Code
		}
		if seen[id] > 1 {
			problem = guanchao.ErrKeyConflict
		}
		if problem != nil {
			out.Failures = append(out.Failures, model.Failure{Object: "industry", Instrument: &id, Coverage: out.Meta.Coverage, Err: model.NewError(model.ErrData, problem)})
		} else if match {
			keep = append(keep, row)
		}
	}
	out.Records = keep
	if q.All && len(keep) > 0 {
		out.Failures = append(out.Failures, model.Failure{Object: "coverage", Coverage: out.Meta.Coverage, Err: model.NewError(model.ErrNotCovered, ErrUnverifiedIndustries)})
	}
	switch {
	case len(out.Records) == 0 && len(out.Failures) == 0:
		out.Completeness = model.NotCovered
	case len(out.Records) == 0:
		out.Completeness = model.Failed
	case len(out.Failures) > 0:
		out.Completeness = model.Partial
	}
}
