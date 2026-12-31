package lixinger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// Funds 是公募基金基础信息，代码对应来源条目，不推断主基金或交易代码。
	Funds Product = "fund"
	// FundProfiles 是基金概况，须另行确认产品和用途。
	FundProfiles Product = "fund/profile"
	fundPageSize         = 500
)

func fundURL(p Product) string {
	switch p {
	case Funds, FundProfiles, FundHoldings, FundManagers, FundSizes, FundNetValues, FundTotalNetValues:
		return origin + "/api/cn/" + string(p)
	}
	return ""
}

var fundScope = guanchao.Scope{Market: model.MarketCN, Asset: model.AssetFund, Granularity: "snapshot"}

func registerFund(c *guanchao.Client, p Product) error {
	scopes := []guanchao.Scope{fundScope}
	env := guanchao.Local | guanchao.Server | guanchao.Scheduled
	switch p {
	case FundHoldings:
		return guanchao.RegisterFor(c, FundHoldingEndpoint(), Source, model.MethodOnline, []guanchao.Scope{dailyFund}, builtin.Bind(Source, model.MethodOnline, fetchFundHoldings), env)
	case FundManagers:
		return guanchao.RegisterFor(c, FundManagerEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, fetchManagers), env)
	case FundSizes:
		return guanchao.RegisterFor(c, FundSizeEndpoint(), Source, model.MethodOnline, []guanchao.Scope{dailyFund}, builtin.Bind(Source, model.MethodOnline, fetchFundSize), env)
	case FundNetValues, FundTotalNetValues:
		return registerNAV(c, p)
	case Funds:
		return guanchao.RegisterFor(c, FundEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, fetchFunds), env)
	case FundProfiles:
		return guanchao.RegisterFor(c, FundProfileEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, fetchProfiles), env)
	}
	return model.ErrUnsupported
}

// FundCodes 是本人已确认的来源代码，单次限 1 至 100 个不重复的六位原码。
type FundCodes []string

func fundCode(s string) bool { return len(s) == 6 && strings.Trim(s, "0123456789") == "" }

func (c FundCodes) describe() (guanchao.Scope, error) {
	if len(c) == 0 || len(c) > 100 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	seen := make(map[string]bool, len(c))
	for _, k := range c {
		if !fundCode(k) || seen[k] {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		seen[k] = true
	}
	return fundScope, nil
}

// FundQuery 二选一填写 Codes 或 MaxPages。指定 Codes 时只发一次。
// 目录模式从 pageIndex=0 读取，以来源总数和 MaxPages 限制本次最多调用次数。
type FundQuery struct {
	Codes    FundCodes
	MaxPages int
}

func (q FundQuery) describe() (guanchao.Scope, error) {
	if q.Codes != nil && q.MaxPages == 0 {
		return q.Codes.describe()
	}
	if q.Codes != nil || q.MaxPages < 1 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return fundScope, nil
}

// FundReference 是当前名录中的一项。Exchange 是来源标签，不能仅凭此确认挂牌。
// PageIndex 从零开始，Row 为页内行号，从一开始。按代码查询时 Total 可缺。
type FundReference struct {
	Code, Name, ShortName, Zone string
	Area, Market, Exchange      string
	FirstLevel, SecondLevel     string
	Inception                   model.Date `json:",omitempty"`
	Delisted                    model.Date `json:",omitempty"`
	PageIndex, Row              int
	Total                       *int `json:",omitempty"`
}

// FundProfile 分开记录原码、主代码和子基金列表，联接关系不算产品内份额。
// ReportDay 是来源财报日期，不能代替公告、采集时间或份额有效期。
type FundProfile struct {
	Code, MainCode, Zone                        string
	SubCodes                                    []string
	Company, Custodian, Operation, ExchangeName string
	ReportDay                                   model.Date `json:",omitempty"`
	Inception                                   model.Date `json:",omitempty"`
	Listed                                      model.Date `json:",omitempty"`
}

// ErrFundSnapshot 表示当前多页名录没有固定版本标识，同一总数无法排除等量变更。
var ErrFundSnapshot = errors.New("lixinger: no stable snapshot across fund pages")

var fundEndpoint = guanchao.NewEndpoint[FundQuery, FundReference]("fund.reference", FundQuery.describe)
var fundProfileEndpoint = guanchao.NewEndpoint[FundCodes, FundProfile]("fund.profile", FundCodes.describe)

// FundEndpoint 查询当前公募基金名录或精确原码，不补写历史。
func FundEndpoint() *guanchao.Endpoint[FundQuery, FundReference] { ep := *fundEndpoint; return &ep }

// FundProfileEndpoint 按来源原码取概况，不按名称或后缀合并份额。
func FundProfileEndpoint() *guanchao.Endpoint[FundCodes, FundProfile] {
	ep := *fundProfileEndpoint
	return &ep
}

func fetchFunds(ctx context.Context, q FundQuery, cursor string) (guanchao.Page[FundReference], error) {
	return fundRows(ctx, Funds, q, cursor, func(b json.RawMessage, code string, page, row int, total *int) (FundReference, error) {
		var v FundReference
		var x struct {
			Name, ShortName, AreaCode, Market, Exchange, FundFirstLevel, FundSecondLevel, InceptionDate, DelistedDate string
		}
		if json.Unmarshal(b, &x) != nil || x.AreaCode != "" && x.AreaCode != "cn" {
			return v, model.ErrProtocol
		}
		v = FundReference{Code: code, Name: x.Name, ShortName: x.ShortName, Zone: zone, Area: x.AreaCode, Market: x.Market, Exchange: x.Exchange, FirstLevel: x.FundFirstLevel, SecondLevel: x.FundSecondLevel, PageIndex: page, Row: row, Total: total}
		var err error
		if v.Inception, err = date(x.InceptionDate); err != nil {
			return v, err
		}
		if v.Delisted, err = date(x.DelistedDate); err != nil {
			return v, err
		}
		if v.Delisted != "" && v.Delisted < v.Inception {
			return v, model.ErrData
		}
		return v, nil
	})
}

func fetchProfiles(ctx context.Context, codes FundCodes, cursor string) (guanchao.Page[FundProfile], error) {
	page, err := fundRows(ctx, FundProfiles, FundQuery{Codes: codes}, cursor, func(b json.RawMessage, code string, _, _ int, _ *int) (FundProfile, error) {
		var r struct {
			Date        string
			Custodian   string   `json:"c_name"`
			TradingName string   `json:"e_t_short_name"`
			Company     string   `json:"f_c_name"`
			Inception   string   `json:"inception_date"`
			Mode        string   `json:"op_mode"`
			Main        string   `json:"m_stock_code"`
			Listed      string   `json:"ipo_date"`
			Children    []string `json:"s_f_stock_codes"`
		}
		var v FundProfile
		if json.Unmarshal(b, &r) != nil || r.Main != "" && !fundCode(r.Main) {
			return v, model.ErrProtocol
		}
		for i, child := range r.Children {
			if !fundCode(child) || slices.Contains(r.Children[:i], child) {
				return v, model.ErrData
			}
		}
		v = FundProfile{Code: code, MainCode: r.Main, SubCodes: r.Children, Company: r.Company, Custodian: r.Custodian, Operation: r.Mode, ExchangeName: r.TradingName, Zone: zone}
		var err error
		if v.ReportDay, err = date(r.Date); err != nil {
			return v, err
		}
		if v.Inception, err = date(r.Inception); err != nil {
			return v, err
		}
		v.Listed, err = date(r.Listed)
		return v, err
	})
	out := &page.Result
	for index, r := range out.Records {
		if r.Value.MainCode == "" {
			out.Failures = append(out.Failures, model.Failure{Object: fmt.Sprintf("profile.%d.main", index+1), Coverage: out.Meta.Coverage, Err: model.NewError(model.ErrNotCovered, nil)})
			out.Completeness = model.Partial
		}
	}
	return page, err
}

// fundRows 按来源代码核对响应。变动名录中页号和行号不能用作跨页身份。
func fundRows[T any](ctx context.Context, p Product, q FundQuery, cursor string, parse func(json.RawMessage, string, int, int, *int) (T, error)) (guanchao.Page[T], error) {
	var page guanchao.Page[T]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	out := &page.Result
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionUnknown, Coverage: model.Coverage{Market: model.MarketCN}}
	fail := func(label string, kind model.ErrorKind, why error) {
		out.Failures = append(out.Failures, model.Failure{Object: label, Coverage: out.Meta.Coverage, Err: model.NewError(kind, why)})
	}
	seen := map[string]bool{}
	rows := map[string]model.Record[T]{}
	var order []string
	var expected *int
	for i := 0; ; i++ {
		args := map[string]any{"pageIndex": i}
		if q.Codes != nil {
			args = map[string]any{"stockCodes": q.Codes}
		}
		resp, err := post(ctx, p, args)
		label := fmt.Sprintf("page.%d", i)
		if err != nil {
			if i == 0 {
				return page, err
			}
			kind := model.ErrTransport
			if kinds := model.ErrorKinds(err); len(kinds) > 0 {
				kind = kinds[0]
			}
			fail(label, kind, errors.Join(err, guanchao.ErrTruncated))
			break
		}
		out.Meta.Collected = &resp.received
		meta := out.Meta
		var total *int
		if len(resp.Total) > 0 && (json.Unmarshal(resp.Total, &total) != nil || total == nil || *total < 0) {
			fail(label, model.ErrProtocol, nil)
			total = nil
		}
		conflict := false
		for j, raw := range resp.Data {
			if err := ctx.Err(); err != nil {
				return guanchao.Page[T]{}, err
			}
			row := fmt.Sprintf("%s.row.%d", label, j+1)
			var fields struct{ StockCode string }
			if json.Unmarshal(raw, &fields) != nil || !fundCode(fields.StockCode) || q.Codes != nil && !slices.Contains(q.Codes, fields.StockCode) {
				fail(row, model.ErrProtocol, nil)
				continue
			}
			code := fields.StockCode
			if seen[code] {
				conflict = true
				delete(rows, code)
				fail(row, model.ErrData, guanchao.ErrKeyConflict)
				continue
			}
			seen[code] = true
			v, err := parse(raw, code, i, j+1, total)
			if err != nil {
				kind := model.ErrProtocol
				if errors.Is(err, model.ErrData) {
					kind = model.ErrData
				}
				fail(row, kind, err)
				continue
			}
			order = append(order, code)
			rows[code] = model.Record[T]{Value: v, Meta: &meta}
		}
		if q.Codes != nil {
			if len(resp.Data) == 0 && len(out.Failures) == 0 {
				out.Completeness = model.NotCovered
				return page, nil
			}
			for index, code := range q.Codes {
				if !seen[code] {
					fail(fmt.Sprintf("request.%d", index+1), model.ErrNotCovered, nil)
				}
			}
			break
		}
		if i == 0 {
			expected = total
		}
		if total == nil {
			fail(label, model.ErrNotCovered, guanchao.ErrTruncated)
			break
		}
		if *expected != *total {
			fail(label, model.ErrData, errors.Join(guanchao.ErrSnapshotChanged, guanchao.ErrTruncated))
			break
		}
		end := i*fundPageSize + len(resp.Data)
		if len(resp.Data) > fundPageSize || end > *total || end < *total && len(resp.Data) < fundPageSize {
			fail(label, model.ErrProtocol, guanchao.ErrTruncated)
			break
		}
		if end == *total {
			break
		}
		if conflict {
			fail(label, model.ErrData, guanchao.ErrTruncated)
			break
		}
		if i+1 == q.MaxPages {
			fail(label, model.ErrNotCovered, errors.Join(guanchao.ErrTruncated, guanchao.ErrPageLimit))
			break
		}
		if i == 0 {
			fail("snapshot", model.ErrNotCovered, ErrFundSnapshot)
		}
	}
	for _, code := range order {
		if row, ok := rows[code]; ok {
			out.Records = append(out.Records, row)
		}
	}
	out.Completeness = model.Complete
	if len(out.Failures) > 0 {
		out.Completeness = model.Partial
		if len(out.Records) == 0 {
			out.Completeness = model.Failed
		}
	}
	return page, nil
}
