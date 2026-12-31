package quantsonar

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// Concepts 读取概念及题材板块的日度名录或当日报送指标，不含成分。
	Concepts Product = "concepts"
	// ConceptMembers 读取单日成分股，另需该产品权限。
	ConceptMembers Product = "concept_members"
)

// ErrUnverifiedConcepts 表示来源没有给出所选范围的应有总数。
var ErrUnverifiedConcepts = errors.New("quantsonar: concept population unconfirmed")

// ConceptQuery 指定交易日。可按来源原码、名称及类型精确筛选。
type ConceptQuery struct {
	Day              model.Date
	Code, Name, Type string
}

// Concept 是来源在 Day 给出的板块。Type、Level 保留来源标签，不推断分类树或生效区间。
type Concept struct {
	Day                           model.Date
	Zone, Code, Name, Type, Level string
}

// ConceptMemberQuery 至少指定板块原码或完整股票身份，两项都有时取交集。
// 查询历史成分时应先独立核对股票的当期代码和场所。
type ConceptMemberQuery struct {
	Day  model.Date
	Code string
	ID   model.InstrumentID `json:",omitzero"`
}

// ConceptMember 是单日的一条归属。Code 是板块原码，Symbol 和 Name 是股票原码和简称。
// 不把一次归属或缺席解释为纳入、撤销或公司持续身份。
type ConceptMember struct {
	Day          model.Date
	Zone, Code   string
	ID           model.InstrumentID
	Symbol, Name string
}

func (q ConceptQuery) describe() (guanchao.Scope, error) {
	if q.Day.Validate() != nil || strings.TrimSpace(q.Code) != q.Code || strings.TrimSpace(q.Name) != q.Name || strings.TrimSpace(q.Type) != q.Type {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return guanchao.Scope{Market: model.MarketCN, Granularity: "day", Dates: &model.DateRange{Start: q.Day, End: q.Day}}, nil
}

func (q ConceptMemberQuery) describe() (guanchao.Scope, error) {
	s, err := (ConceptQuery{Day: q.Day, Code: q.Code}).describe()
	if err != nil {
		return guanchao.Scope{}, err
	}
	s.Asset = model.AssetStock
	if q.ID != (model.InstrumentID{}) {
		if _, err := symbol(q.ID); err != nil {
			return guanchao.Scope{}, err
		}
		s.Venue = q.ID.Venue
	} else if q.Code == "" {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return s, nil
}

var conceptEndpoint = guanchao.NewEndpoint[ConceptQuery, Concept]("sector.concepts", ConceptQuery.describe)
var conceptMemberEndpoint = guanchao.NewEndpoint[ConceptMemberQuery, ConceptMember]("sector.concept_members", ConceptMemberQuery.describe)

// ConceptEndpoint 返回单日板块名称及标签端点。
func ConceptEndpoint() *guanchao.Endpoint[ConceptQuery, Concept] {
	ep := *conceptEndpoint
	return &ep
}

// ConceptMemberEndpoint 返回按股票或板块双向检索日度归属的端点。
func ConceptMemberEndpoint() *guanchao.Endpoint[ConceptMemberQuery, ConceptMember] {
	ep := *conceptMemberEndpoint
	return &ep
}

func registerConcepts(c *guanchao.Client) error {
	scopes := []guanchao.Scope{{Market: model.MarketCN, Granularity: "day"}}
	env := guanchao.Local | guanchao.Server | guanchao.Scheduled
	if err := guanchao.RegisterFor(c, ConceptEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, fetchConcepts), env); err != nil {
		return err
	}
	return guanchao.RegisterFor(c, ConceptMetricsEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, fetchConceptMetrics), env)
}

func registerConceptMembers(c *guanchao.Client) error {
	var scopes []guanchao.Scope
	for _, v := range []model.Venue{"", model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		scopes = append(scopes, guanchao.Scope{Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Granularity: "day"})
	}
	return guanchao.RegisterFor(c, ConceptMemberEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, fetchConceptMembers), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func (q ConceptQuery) parameters() (url.Values, model.Provenance) {
	args, meta := conceptParams(q.Day, q.Code)
	if q.Name != "" {
		args.Set("name", q.Name)
	}
	if q.Type != "" {
		args.Set("idx_type", q.Type)
	}
	return args, meta
}

func fetchConcepts(ctx context.Context, q ConceptQuery, cursor string) (guanchao.Page[Concept], error) {
	if cursor != "" {
		return guanchao.Page[Concept]{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	args, meta := q.parameters()
	page, err := rows(ctx, "/v1/market/concepts", args, meta, 6000, q.parse)
	checkConceptRows(&page.Result, q.Code != "", func(v Concept) conceptKey { return conceptKey{code: v.Code} })
	return page, err
}

func fetchConceptMembers(ctx context.Context, q ConceptMemberQuery, cursor string) (guanchao.Page[ConceptMember], error) {
	if cursor != "" {
		return guanchao.Page[ConceptMember]{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	args, meta := conceptParams(q.Day, q.Code)
	if q.ID != (model.InstrumentID{}) {
		sym, _ := symbol(q.ID)
		args.Set("con_symbol", sym)
	}
	page, err := rows(ctx, "/v1/market/concept-members", args, meta, 6000, q.parse)
	exact := q.Code != "" && q.ID != (model.InstrumentID{})
	checkConceptRows(&page.Result, exact, func(v ConceptMember) conceptKey { return conceptKey{code: v.Code, id: v.ID} })
	return page, err
}

type conceptKey struct {
	code string
	id   model.InstrumentID
}

func conceptParams(day model.Date, code string) (url.Values, model.Provenance) {
	args := url.Values{"trade_date": {strings.ReplaceAll(string(day), "-", "")}}
	if code != "" {
		args.Set("symbol", code)
	}
	meta := model.Provenance{
		Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionDate,
		Coverage: model.Coverage{Market: model.MarketCN, Dates: &model.DateRange{Start: day, End: day}},
	}
	return args, meta
}

// 每次只读一天，仅完整指定业务键时可以用单条返回确认该项。
// 板块名称不是身份。同一日的同一业务键重复时隔离全部冲突行。
func checkConceptRows[T any](out *model.Result[T], exact bool, key func(T) conceptKey) {
	if len(out.Records) == 0 {
		return
	}
	count := map[conceptKey]int{}
	for _, row := range out.Records {
		count[key(row.Value)]++
	}
	keep := out.Records[:0]
	for _, row := range out.Records {
		k := key(row.Value)
		if count[k] == 1 {
			keep = append(keep, row)
			continue
		}
		f := model.Failure{Object: "concept", Coverage: out.Meta.Coverage, Err: model.NewError(model.ErrData, guanchao.ErrKeyConflict)}
		if k.id != (model.InstrumentID{}) {
			f.Instrument = &k.id
		}
		out.Failures = append(out.Failures, f)
	}
	out.Records = keep
	if !exact && len(keep) > 0 {
		out.Failures = append(out.Failures, model.Failure{Object: "coverage", Coverage: out.Meta.Coverage, Err: model.NewError(model.ErrNotCovered, ErrUnverifiedConcepts)})
	}
	if len(keep) == 0 {
		out.Completeness = model.Failed
	} else if len(out.Failures) > 0 {
		out.Completeness = model.Partial
	}
}

type conceptWire struct {
	Symbol, Name   string
	Day            string `json:"trade_date"`
	Type           string `json:"idx_type"`
	Level, Leading json.RawMessage
	LeaderCode     json.RawMessage `json:"leading_code"`
	Change         json.RawMessage `json:"pct_change"`
	LeaderChange   json.RawMessage `json:"leading_pct"`
	Turnover       json.RawMessage `json:"turnover_rate"`
	Value          json.RawMessage `json:"total_mv"`
	Up             json.RawMessage `json:"up_num"`
	Down           json.RawMessage `json:"down_num"`
}

func (q ConceptQuery) parse(raw json.RawMessage) (Concept, error) {
	return q.read(raw, new(conceptWire))
}

func (q ConceptQuery) read(raw json.RawMessage, r *conceptWire) (Concept, error) {
	if strictjson.DecodeExtensible(raw, r) != nil || !conceptMatch(q.Day, q.Code, r.Day, r.Symbol) || q.Name != "" && q.Name != r.Name || q.Type != "" && q.Type != r.Type {
		return Concept{}, model.ErrProtocol
	}
	out := Concept{Code: r.Symbol, Day: q.Day, Zone: "Asia/Shanghai", Name: r.Name, Type: r.Type}
	// OpenAPI 未列层级类型，仅保留文本或数字原值，不作数值运算。
	if len(r.Level) > 0 && string(r.Level) != "null" {
		if r.Level[0] >= '0' && r.Level[0] <= '9' || r.Level[0] == '-' {
			out.Level = string(r.Level)
		} else if json.Unmarshal(r.Level, &out.Level) != nil {
			return Concept{}, model.ErrProtocol
		}
	}
	return out, nil
}

func (q ConceptMemberQuery) parse(raw json.RawMessage) (ConceptMember, error) {
	var r struct {
		Symbol, Name string
		Day          string `json:"trade_date"`
		Constituent  string `json:"con_symbol"`
	}
	if strictjson.DecodeExtensible(raw, &r) != nil || !conceptMatch(q.Day, q.Code, r.Day, r.Symbol) {
		return ConceptMember{}, model.ErrProtocol
	}
	id, err := stockID(r.Constituent)
	if err != nil || q.ID != (model.InstrumentID{}) && q.ID != id {
		return ConceptMember{}, model.ErrProtocol
	}
	return ConceptMember{Code: r.Symbol, Day: q.Day, Zone: "Asia/Shanghai", ID: id, Symbol: r.Constituent, Name: r.Name}, nil
}

func conceptMatch(day model.Date, code, rawDay, rawCode string) bool {
	d, err := date(rawDay)
	return err == nil && d == day && rawCode != "" && strings.TrimSpace(rawCode) == rawCode && (code == "" || rawCode == code)
}
