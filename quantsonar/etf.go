package quantsonar

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ETFs 读取基础信息，不包含行情、净值或成分。
const ETFs Product = "basic"

var (
	// ErrETFStatus 表示未提供状态，或 P 在参数和响应说明中的解释不一致。
	ErrETFStatus = errors.New("quantsonar: ETF listing status unconfirmed")
	// ErrUnverifiedETFs 表示未获对应场所及筛选范围的应有总数。
	ErrUnverifiedETFs = errors.New("quantsonar: ETF population unconfirmed")
)

// ETFQuery 限定一个场所。可填六位交易代码和来源状态 L、D 或 P。
type ETFQuery struct {
	Venue        model.Venue
	Code, Status string
}

// ETFReference 保留场内工具原报，不推断产品键、份额类别或历史可见范围。
// Setup 和 Listed 为业务日期。ManagementFee 为来源原数，未确认倍率，不换算。
type ETFReference struct {
	ID                                       model.InstrumentID
	Zone, Symbol, Exchange, Status, Type     string
	Name, ShortName, ExtendedName            string
	IndexCode, IndexName, Manager, Custodian string
	Setup                                    model.Date     `json:",omitempty"`
	Listed                                   model.Date     `json:",omitempty"`
	ManagementFee                            *model.Decimal `json:",omitempty"`
}

func etfScope(v model.Venue) guanchao.Scope {
	return guanchao.Scope{Market: model.MarketCN, Asset: model.AssetETF, Venue: v, Granularity: "snapshot"}
}

func etfCode(s string) bool   { return len(s) == 6 && strings.Trim(s, "0123456789") == "" }
func etfStatus(s string) bool { return s == "" || s == "L" || s == "D" || s == "P" }

var etfEndpoint = guanchao.NewEndpoint[ETFQuery, ETFReference]("etf.reference", func(q ETFQuery) (guanchao.Scope, error) {
	if q.Venue != model.VenueXSHG && q.Venue != model.VenueXSHE {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	if q.Code != "" && !etfCode(q.Code) || !etfStatus(q.Status) {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return etfScope(q.Venue), nil
})

// ETFEndpoint 按所查询场所读取当前 ETF 条目。
func ETFEndpoint() *guanchao.Endpoint[ETFQuery, ETFReference] { ep := *etfEndpoint; return &ep }

func registerETFs(c *guanchao.Client) error {
	return guanchao.RegisterFor(c, ETFEndpoint(), Source, model.MethodOnline,
		[]guanchao.Scope{etfScope(model.VenueXSHG), etfScope(model.VenueXSHE)},
		builtin.Bind(Source, model.MethodOnline, fetchETFs), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func fetchETFs(ctx context.Context, q ETFQuery, cursor string) (guanchao.Page[ETFReference], error) {
	if cursor != "" {
		return guanchao.Page[ETFReference]{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	exchange, suffix := "SSE", "SH"
	if q.Venue == model.VenueXSHE {
		exchange, suffix = "SZSE", "SZ"
	}
	args := url.Values{"exchange": {exchange}}
	if q.Code != "" {
		args.Set("symbol", q.Code+"."+suffix)
	}
	if q.Status != "" {
		args.Set("list_status", q.Status)
	}
	meta := model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionUnknown, Coverage: model.Coverage{Market: model.MarketCN}}
	counts := map[string]int{}
	page, err := rows(ctx, "/v1/etf/basic", args, meta, 6000, func(b json.RawMessage) (ETFReference, error) {
		var v ETFReference
		var x struct {
			Symbol, CSName, ExtName, CName, Exchange string
			Setup                                    string          `json:"setup_date"`
			List                                     string          `json:"list_date"`
			Status                                   string          `json:"list_status"`
			Type                                     string          `json:"etf_type"`
			IndexCode                                string          `json:"index_code"`
			IndexName                                string          `json:"index_name"`
			Manager                                  string          `json:"mgr_name"`
			Custodian                                string          `json:"custod_name"`
			Fee                                      json.RawMessage `json:"mgt_fee"`
		}
		if strictjson.DecodeExtensible(b, &x) != nil {
			return v, model.ErrProtocol
		}
		code, ok := strings.CutSuffix(x.Symbol, "."+suffix)
		if !ok || !etfCode(code) || x.Exchange != suffix || q.Code != "" && code != q.Code {
			return v, model.ErrProtocol
		}
		counts[code]++
		if counts[code] > 1 {
			return v, model.NewError(model.ErrData, guanchao.ErrKeyConflict)
		}
		if !etfStatus(x.Status) || q.Status != "" && q.Status != x.Status {
			return v, model.ErrProtocol
		}
		id := model.InstrumentID{Market: model.MarketCN, Venue: q.Venue, Asset: model.AssetETF, Code: code}
		v = ETFReference{ID: id, Zone: "Asia/Shanghai", Symbol: x.Symbol, Exchange: x.Exchange, Status: x.Status, Type: x.Type, Name: x.CName, ShortName: x.CSName, ExtendedName: x.ExtName, IndexCode: x.IndexCode, IndexName: x.IndexName, Manager: x.Manager, Custodian: x.Custodian}
		var err error
		if v.Setup, err = date(x.Setup); err != nil {
			return v, err
		}
		if v.Listed, err = date(x.List); err != nil {
			return v, err
		}
		if v.Listed != "" && v.Listed < v.Setup {
			return v, model.ErrData
		}
		fee, err := number(x.Fee, "", "")
		if err != nil {
			return v, err
		}
		v.ManagementFee = fee.Number
		return v, nil
	})
	out := &page.Result
	if err != nil || len(out.Records) == 0 {
		return page, err
	}
	out.Records = slices.DeleteFunc(out.Records, func(r model.Record[ETFReference]) bool { return counts[r.Value.ID.Code] > 1 })
	if len(out.Records) == 0 {
		out.Completeness = model.Failed
		return page, nil
	}
	for _, row := range out.Records {
		if row.Value.Status == "" || row.Value.Status == "P" {
			out.Failures = append(out.Failures, model.Failure{Instrument: &row.Value.ID, Object: "status", Coverage: meta.Coverage, Err: model.NewError(model.ErrNotCovered, ErrETFStatus)})
		}
	}
	if q.Code == "" {
		out.Failures = append(out.Failures, model.Failure{Object: "population", Coverage: meta.Coverage, Err: model.NewError(model.ErrNotCovered, ErrUnverifiedETFs)})
	}
	if len(out.Failures) > 0 {
		out.Completeness = model.Partial
	}
	return page, nil
}
