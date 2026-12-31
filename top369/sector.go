package top369

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/sector"
)

// System 是 369 数据明确区分的原始分类来源。不同体系中相同代码或名称不能互换。
type System string

const (
	EMIndustry  System = "em"
	THSIndustry System = "ths"
	EMConcept   System = "em_gn"
	THSConcept  System = "ths_gn"
)

// FlowQuery 为单一来源的上海交易日。行业必须有代码，概念省略代码时请求当日截面。
// 调用前应独立核对产品与板块身份，不能直接填入其他来源的分类代码。
type FlowQuery struct {
	System System
	Code   string
	Day    model.Date
}

var codes = map[System]*regexp.Regexp{
	EMIndustry:  regexp.MustCompile("^BK[0-9]{4}$"),
	EMConcept:   regexp.MustCompile("^BK[0-9]{4}$"),
	THSIndustry: regexp.MustCompile("^881[0-9]{3}$"),
	THSConcept:  regexp.MustCompile("^88[0-9]{4}$"),
}

func (s System) normalize(code string) string {
	switch s {
	case THSConcept:
		if len(code) == 9 {
			return strings.TrimSuffix(code, ".TI")
		}
	case EMConcept:
		return strings.ToUpper(code)
	}
	return code
}

func (p Product) describe(q FlowQuery) (gc.Scope, error) {
	if q.Day.Validate() != nil || codes[q.System] == nil {
		return gc.Scope{}, model.ErrInvalidRequest
	}
	if (q.System == EMIndustry || q.System == THSIndustry) != (p == IndustryFlows) {
		return gc.Scope{}, model.ErrUnsupported
	}
	if (p == IndustryFlows || q.Code != "") && !codes[q.System].MatchString(q.System.normalize(q.Code)) {
		return gc.Scope{}, model.ErrInvalidRequest
	}
	if q.System == EMConcept && q.Day < "2014-08-25" || q.System == THSConcept && q.Day < "2024-09-10" {
		return gc.Scope{}, model.ErrNotCovered
	}
	return gc.Scope{Market: model.MarketCN, Granularity: "day", Dates: &model.DateRange{Start: q.Day, End: q.Day}}, nil
}

func (q FlowQuery) params() url.Values {
	v := url.Values{"source": {string(q.System)}}
	if q.Code == "" {
		v.Set("date", string(q.Day))
	} else {
		v.Set("code", q.System.normalize(q.Code))
		v.Set("start_date", string(q.Day))
		v.Set("end_date", string(q.Day))
	}
	return v
}

// FlowBand 的 Net 以人民币元计，Percent 为百分数。未给出方向、成交分类算法或阈值时不代填。
type FlowBand struct {
	Net, Percent *model.Value
}

// SectorFlow 是板块级的盘后估算原报。Key.Version 保持未知，不能代替当时的实际成员档案。
// Row 是从 1 开始的响应行号，Total 是本批返回行数。两者均不能证明官方排名和市场覆盖。
// 数值未提供时为 nil，显式空值保留 Missing。CompanyCount 是来源统计的公司数。
type SectorFlow struct {
	Key      sector.Key
	Received model.Instant
	// RawCode 保留原报写法，Code 统一大写 BK 前缀和无后缀的六位数字。
	RawCode, Code, Name, Zone string
	Day                       model.Date
	Level, CompanyCount       *int
	Row, Total                int
	CrossSection              bool
	Close, ChangePercent      *model.Value
	// EM 给出主力及四档资金。主力不能直接用四档相加。
	Main, SuperLarge, Large, Medium, Small FlowBand
	// THS 给出三列人民币元金额，Difference 为净流入原报减去买卖两侧之差。
	Inflow, Outflow, NetInflow *model.Value
	Difference                 *model.Decimal
	LeadName                   string
	LeadChangePercent          *model.Value
}

// ErrFlowCoverage 提醒当前原报无法证明历史成员版本、完整排名范围或可见时刻。
var ErrFlowCoverage = errors.New("top369: unverified membership, publication and ranking scope")

// ErrNetDifference 表示流入减流出与原报净额不一致，不能覆盖原报。
var ErrNetDifference = errors.New("top369: difference between reported and recomputed net inflow")

func (p Product) endpoint() *gc.Endpoint[FlowQuery, SectorFlow] {
	if p == IndustryFlows {
		return IndustryFlowEndpoint()
	}
	return ConceptFlowEndpoint()
}

var industry = gc.NewEndpoint[FlowQuery, SectorFlow]("sector.industry_flows", IndustryFlows.describe)
var concept = gc.NewEndpoint[FlowQuery, SectorFlow]("sector.concept_flows", ConceptFlows.describe)

// IndustryFlowEndpoint 读取单行业、单日的原生资金与行情字段。
func IndustryFlowEndpoint() *gc.Endpoint[FlowQuery, SectorFlow] { ep := *industry; return &ep }

// ConceptFlowEndpoint 读取单概念、单日原报或同一来源的单日概念截面。
func ConceptFlowEndpoint() *gc.Endpoint[FlowQuery, SectorFlow] { ep := *concept; return &ep }

// MemberQuery 将同一业务日、分类体系和原码传给 sector.Directory.Members。
// version 必须已由调用者依据独立资料核实。不能用今天收到的资金原报证明更早时点的可见性。
// 返回的档案须另核完整性、成员和实际可见版本，不自动求和或补成员。
func (v SectorFlow) MemberQuery(version string, asOf time.Time) (sector.Query, error) {
	if strings.TrimSpace(version) == "" || v.Code == "" || v.Day.Validate() != nil || asOf.IsZero() {
		return sector.Query{}, model.ErrInvalidRequest
	}
	if v.Received.Time().IsZero() || asOf.Before(v.Received.Time()) {
		return sector.Query{}, model.ErrTimeUncertain
	}
	key := v.Key
	key.Version = version
	return sector.Query{Key: key, Code: v.Code, Day: v.Day, AsOf: asOf}, nil
}
