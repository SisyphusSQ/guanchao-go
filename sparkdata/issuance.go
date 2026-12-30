package sparkdata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/table"
)

// IssuanceQuery 每次显式请求一只股票的一页。先核实来源证券代码及其有效期。
// Page 从 1 开始，Size 为 1 到 2000，聚合多返时按返回顺序只读前 Size 行并报截断。不按当前证券身份合并历史发行方案。
type IssuanceQuery struct {
	ID         model.InstrumentID
	Page, Size int
}

func scope(v model.Venue) guanchao.Scope {
	return guanchao.Scope{Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Granularity: "event"}
}

func (q IssuanceQuery) describe() (guanchao.Scope, error) {
	id := q.ID
	if id.Validate() != nil || q.Page < 1 || q.Size < 1 || q.Size > 2000 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	bj := id.Market == model.MarketCN && id.Venue == model.VenueBJSE && id.Asset == model.AssetStock && len(id.Code) == 6 && strings.HasPrefix(id.Code, "920") && strings.Trim(id.Code, "0123456789") == ""
	if !ashare.InSHSZRange(id) && !bj {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	return scope(id.Venue), nil
}

func (q IssuanceQuery) symbol() string {
	switch q.ID.Venue {
	case model.VenueXSHG:
		return q.ID.Code + ".SH"
	case model.VenueXSHE:
		return q.ID.Code + ".SZ"
	default:
		return q.ID.Code + ".BJ"
	}
}

// Issuance 是没有稳定方案和公告标识的增发原报。阶段取自 Progress，不能据此推测实际生效。
// 日期按上海市场日。GeneratedAt 为服务生成时刻，不是发行人首次公告时刻。
// 价格、股数和募集款保留来源原数及其计量声明。未核实倍率时不能直接相乘。
type Issuance struct {
	ID                                   model.InstrumentID
	Symbol, Name, Zone                   string
	Type, Progress, Method, ExRightFlag  string
	Schema, GeneratedAt, Currency, Units string
	// FieldUnits 是网关提供的分字段单位，同页共享，仅供读取。
	FieldUnits                                         map[string]string
	Page, Row                                          int
	Proposal, Meeting, Approval, Intent                model.Date `json:",omitempty"`
	IssueOnline, ApplyOffline, Record, Priority        model.Date `json:",omitempty"`
	ResultAnnounced, Listed, ExDate                    model.Date `json:",omitempty"`
	Price, PriceFloor, PriceCeiling                    *model.Decimal
	Volume, PrivateVolume, OnlineVolume, OfflineVolume *model.Decimal
	// PriorityPerTen 是老股东每十股优先配售比例，不是本次实际发行数量。
	PriorityPerTen    *model.Decimal
	Gross, Costs, Net *model.Decimal
}

// ErrCoverage 标记单页不具备完整历史、稳定方案与版本关系。
var ErrCoverage = errors.New("sparkdata: single issuance page without versioned history")

var ep = guanchao.NewEndpoint[IssuanceQuery, Issuance]("equity.reported_issuances", IssuanceQuery.describe)

// IssuanceEndpoint 只取增发原报，不自动翻页或推断公告时间。
func IssuanceEndpoint() *guanchao.Endpoint[IssuanceQuery, Issuance] { e := *ep; return &e }

func fetch(ctx context.Context, q IssuanceQuery, cursor string) (guanchao.Page[Issuance], error) {
	var page guanchao.Page[Issuance]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	body, err := json.Marshal(map[string]any{"parameters": map[string]any{"stockObject": []string{q.symbol()}, "pageNo": q.Page, "pageSize": q.Size}})
	if err != nil {
		return page, model.ErrInvalidRequest
	}
	r, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodPost, URL: url, Body: body, ContentType: "application/json", RequireAuth: true})
	if err != nil {
		if r.StatusCode == http.StatusBadRequest {
			return page, model.NewError(model.ErrInvalidRequest, err)
		}
		return page, err
	}
	received, err := quotereport.Received(r)
	if err != nil {
		return page, err
	}
	e, rows, err := unpack(r.Body, received)
	if err != nil {
		return page, err
	}
	// 来源允许业务聚合多返。按用户请求限制读取行数，满页或多返都明确标缺。
	if len(rows) > q.Size {
		rows = rows[:q.Size]
	}
	out := &page.Result
	cov := model.Coverage{Market: q.ID.Market}
	out.Meta = model.Provenance{Source: Source, Origin: model.OriginRaw, Method: model.MethodOnline, Collected: &received, Coverage: cov, Precision: model.PrecisionDate}
	if len(rows) == 0 {
		out.Completeness = model.NotCovered
		return page, nil
	}
	fail := func(name string, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, model.Failure{Instrument: &q.ID, Object: name, Coverage: cov, Err: model.NewError(kind, cause)})
	}
	for i, row := range rows {
		if err := ctx.Err(); err != nil {
			return guanchao.Page[Issuance]{}, err
		}
		v, k, err := q.read(row)
		if err != nil {
			kind := model.ErrData
			if errors.Is(err, model.ErrProtocol) {
				kind = model.ErrProtocol
			}
			fail(fmt.Sprintf("row.%d.%s", i+1, k), kind, err)
			continue
		}
		v.Page, v.Row = q.Page, i+1
		v.Schema, v.GeneratedAt = e.Meta.Schema, e.Meta.Generated
		v.Currency, v.Units, v.FieldUnits = e.Meta.Contract.Currency, e.Meta.Contract.label, e.Meta.Contract.fields
		out.Records = append(out.Records, model.Record[Issuance]{Value: v})
	}
	fail("history", model.ErrNotCovered, ErrCoverage)
	if len(rows) == q.Size {
		fail("limit", model.ErrNotCovered, guanchao.ErrTruncated)
	}
	out.Completeness = model.Partial
	if len(out.Records) == 0 {
		out.Completeness = model.Failed
	}
	return page, nil
}

func (q IssuanceQuery) read(row json.RawMessage) (Issuance, string, error) {
	var fields map[string]json.RawMessage
	if strictjson.DecodeExtensible(row, &fields) != nil || fields == nil {
		return Issuance{}, "record", model.ErrProtocol
	}
	v := Issuance{ID: q.ID, Zone: "Asia/Shanghai"}
	for _, f := range []struct {
		key string
		dst *string
	}{
		{"stockcode", &v.Symbol}, {"stockname", &v.Name}, {"issuetype", &v.Type}, {"eventprocedurecode", &v.Progress}, {"issuemethod", &v.Method}, {"ifexrightashare", &v.ExRightFlag},
	} {
		if raw := fields[f.key]; raw != nil && json.Unmarshal(raw, f.dst) != nil {
			return Issuance{}, f.key, model.ErrProtocol
		}
	}
	if v.Symbol != q.symbol() && v.Symbol != q.ID.Code {
		return Issuance{}, "stockcode", model.ErrProtocol
	}
	evidence := strings.TrimSpace(v.Progress) != ""
	for _, f := range []struct {
		key string
		dst *model.Date
	}{
		{"advancedate", &v.Proposal}, {"smdecipubldate", &v.Meeting}, {"csrcapprovalpubldate", &v.Approval}, {"intentletterpubldate", &v.Intent}, {"issuedateonline", &v.IssueOnline}, {"applystartdatelpoffline", &v.ApplyOffline}, {"rightregdate", &v.Record}, {"prefpladateh", &v.Priority}, {"listannouncedate", &v.ResultAnnounced}, {"newsharelistdate", &v.Listed}, {"exrightdate", &v.ExDate},
	} {
		if raw := fields[f.key]; raw != nil && string(raw) != "null" {
			var text string
			if json.Unmarshal(raw, &text) != nil {
				return Issuance{}, f.key, model.ErrProtocol
			}
			d, err := model.ParseDate(text)
			if err != nil {
				return Issuance{}, f.key, model.ErrInvalidTime
			}
			*f.dst = d
			evidence = true
		}
	}
	for _, f := range []struct {
		key string
		dst **model.Decimal
	}{
		{"issueprice", &v.Price}, {"issuepricefloor", &v.PriceFloor}, {"issuepriceceiling", &v.PriceCeiling},
		{"issuevol", &v.Volume}, {"tailoredplavollp", &v.PrivateVolume}, {"publicoffervolonline", &v.OnlineVolume}, {"plavollpoffline", &v.OfflineVolume}, {"prefplaratioh", &v.PriorityPerTen},
		{"sniproceeds", &v.Gross}, {"issuecost", &v.Costs}, {"sninetproceeds", &v.Net},
	} {
		raw := fields[f.key]
		if raw == nil || string(raw) == "null" {
			continue
		}
		if raw[0] != '-' && (raw[0] < '0' || raw[0] > '9') {
			return Issuance{}, f.key, model.ErrProtocol
		}
		n, err := (table.Cell{Raw: string(raw)}).Decimal()
		if err != nil {
			return Issuance{}, f.key, err
		}
		if n.Sign() < 0 && f.key != "sninetproceeds" {
			return Issuance{}, f.key, model.ErrInvalidValue
		}
		*f.dst = &n
		evidence = true
	}
	if !evidence {
		return Issuance{}, "record", model.ErrProtocol
	}
	if v.PriceFloor != nil && v.PriceCeiling != nil && v.PriceFloor.Cmp(*v.PriceCeiling) > 0 {
		return Issuance{}, "issuepricefloor", model.ErrInvalidValue
	}
	return v, "", nil
}
