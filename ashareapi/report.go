package ashareapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// ResearchLists 为专业版研报列表，不附带正文。
	ResearchLists Product = "research_lists"
	// ResearchTexts 为逐篇获权的研报文字，不包含附件或 PDF。
	ResearchTexts Product = "research_texts"
)

// ReportSubject 二选一。Stock 为沪深单券，Sector 为已核实分类与适用期的来源行业板块。
// 来源板块可能是主题，SDK 不从代码推断分类。
type ReportSubject struct {
	Stock  model.InstrumentID `json:",omitzero"`
	Sector string             `json:",omitempty"`
}

func (s ReportSubject) scope() (guanchao.Scope, error) {
	if s.Sector != "" {
		if s.Stock != (model.InstrumentID{}) {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		return sectorScope(s.Sector, "event")
	}
	if !ashare.InSHSZRange(s.Stock) {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	return newsScope, nil
}

func (s ReportSubject) code() string {
	if s.Sector != "" {
		return s.Sector
	}
	return stockCode(s.Stock)
}

// ReportListQuery 只查询指定偏移的一页。Limit 1 到 20，来源可能多给余量。
// 不按返回条数推断历史终点。Offset 从零起，不能作为跨日断点。
type ReportListQuery struct {
	ReportSubject
	Offset, Limit int
}

func (q ReportListQuery) describe() (guanchao.Scope, error) {
	if q.Offset < 0 || q.Limit < 1 || q.Limit > 20 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return q.scope()
}

// ReportItem 只保留本页明示的研报信息。RawTime 未注明时区。
// Rating 为空时不补评级，不从标题推定机构、作者或修订关系。
type ReportItem struct {
	AccountDelivery
	ReportSubject
	ID, Symbol, Title, Type, TypeName, Rating, RawTime string
	Offset, Row                                        int
}

var reportListEP = guanchao.NewEndpoint[ReportListQuery, ReportItem]("research.reported_list", ReportListQuery.describe)

// ReportListEndpoint 按单券或行业板块取得一页原始目录。
func ReportListEndpoint() *guanchao.Endpoint[ReportListQuery, ReportItem] {
	ep := *reportListEP
	return &ep
}

func reportScopes() []guanchao.Scope {
	return []guanchao.Scope{newsScope, {Market: model.MarketCN, Granularity: "event"}}
}

func (a *account) registerReports(c *guanchao.Client) error {
	return guanchao.RegisterFor(c, ReportListEndpoint(), Source, model.MethodOnline, reportScopes(), builtin.Bind(Source, model.MethodOnline, a.reports), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func (s ReportSubject) failure(cov model.Coverage, object string, kind model.ErrorKind, cause error) model.Failure {
	f := model.Failure{Object: object, Coverage: cov, Err: model.NewError(kind, cause)}
	if s.Sector == "" {
		f.Instrument = &s.Stock
	}
	return f
}

func reportMeta(raw accountResponse) model.Provenance {
	return model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionUnknown, Coverage: model.Coverage{Market: model.MarketCN}, Collected: &raw.Received}
}

func validReportID(id string) bool {
	return id != "" && !strings.ContainsAny(id, "?#") && !strings.Contains(id, "://") && strings.IndexFunc(id, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) < 0
}

type reportRow struct {
	ID, Symbol, Title, Type, TypeStr, Time, TZPJ string
}

func (a *account) reports(ctx context.Context, q ReportListQuery, cursor string) (guanchao.Page[ReportItem], error) {
	var page guanchao.Page[ReportItem]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	code := q.code()
	raw, err := a.read(ctx, "report", url.Values{"code": {code}, "limit": {strconv.Itoa(q.Limit)}, "offset": {strconv.Itoa(q.Offset)}})
	if err != nil {
		return page, err
	}
	out := &page.Result
	out.Meta = reportMeta(raw)
	fail := func(object string, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, q.failure(out.Meta.Coverage, object, kind, cause))
	}
	if raw.limited() {
		fail("rate", model.ErrRateLimited, nil)
	}
	var rows []json.RawMessage
	if json.Unmarshal(raw.Data, &rows) != nil || rows == nil {
		fail("page", model.ErrProtocol, nil)
	} else if len(rows) == 0 {
		fail("page", model.ErrNotCovered, nil)
	} else {
		// 无稳定快照及可核总数，空页和短页均不能证明全量。
		var cause error
		if q.Offset > 0 {
			cause = guanchao.ErrTruncated
		}
		fail("coverage", model.ErrNotCovered, cause)
	}
	seen := make(map[string]reportRow)
	conflict := make(map[string]bool)
	for i, item := range rows {
		var r reportRow
		object := fmt.Sprintf("row.%d", i+1)
		if json.Unmarshal(item, &r) != nil || !validReportID(r.ID) || r.Symbol != code || strings.TrimSpace(r.Title) == "" || !noticeTime(r.Time) {
			fail(object, model.ErrProtocol, nil)
			continue
		}
		if prior, ok := seen[r.ID]; ok {
			if prior != r {
				conflict[r.ID] = true
				fail(object, model.ErrData, guanchao.ErrKeyConflict)
			}
			continue
		}
		seen[r.ID] = r
		v := ReportItem{AccountDelivery: raw.AccountDelivery, ReportSubject: q.ReportSubject, ID: r.ID, Symbol: r.Symbol, Title: r.Title, Type: r.Type, TypeName: r.TypeStr, RawTime: r.Time, Rating: r.TZPJ, Offset: q.Offset, Row: i + 1}
		out.Records = append(out.Records, model.Record[ReportItem]{Value: v})
	}
	out.Records = slices.DeleteFunc(out.Records, func(r model.Record[ReportItem]) bool { return conflict[r.Value.ID] })
	out.Completeness = model.Partial
	if len(out.Records) == 0 {
		out.Completeness = model.Failed
	}
	return page, nil
}

// ErrReportVersion 表示来源未提供可验证的具体报告版本和原始文件对应关系。
var ErrReportVersion = errors.New("ashareapi: report version unverified")
