package meoz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	monitorOrigin = "https://sz.meoz.cn:6688"
	monitorFields = "type,symbol,name,startdate,enddate,reason"
)

// ErrMonitorCoverage 表示原报缺公告编号、版本、首次可知时点与全量依据。
var ErrMonitorCoverage = errors.New("meoz: unverified regulatory disclosure coverage")

// MonitorQuery 按本人确认身份的沪深单券和交易日查询日内库交易监管记录。
type MonitorQuery struct {
	ID  model.InstrumentID
	Day model.Date
}

func (q MonitorQuery) scope() (guanchao.Scope, error) {
	if q.Day.Validate() != nil || q.ID.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if !ashare.InSHSZRange(q.ID) {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	s := historyScope
	s.Venue = q.ID.Venue
	s.Dates = &model.DateRange{Start: q.Day, End: q.Day}
	return s, nil
}

// ReportedMonitor 表示当次返回的交易所风险提示或严重异常波动原报。
// 起止日均按来源字段保留。它们不等于交易所公布日或独立的解除日期。
type ReportedMonitor struct {
	ID                 model.InstrumentID
	Symbol, Zone, Type string
	Name, Reason       *string
	Start, End         model.Date `json:",omitempty"`
}

func (r ReportedMonitor) rowScope() (*model.InstrumentID, model.Date, bool) {
	return &r.ID, "", r.Start == "" || r.End == "" || r.Reason == nil
}

func (q MonitorQuery) decode(raw json.RawMessage, cols map[string]int) (ReportedMonitor, error) {
	var values []*string
	var v ReportedMonitor
	if json.Unmarshal(raw, &values) != nil || len(values) != len(cols) {
		return v, model.ErrProtocol
	}
	kind, sym := values[cols["type"]], values[cols["symbol"]]
	if kind == nil || *kind != "交易所风险提示" && *kind != "严重异常波动" || sym == nil || *sym != q.ID.Code {
		return v, model.ErrProtocol
	}
	v = ReportedMonitor{ID: q.ID, Symbol: *sym, Zone: "Asia/Shanghai", Type: *kind, Name: values[cols["name"]], Reason: values[cols["reason"]]}
	for k, d := range map[string]*model.Date{"startdate": &v.Start, "enddate": &v.End} {
		if s := values[cols[k]]; s != nil {
			day, err := compactDate(*s)
			if err != nil {
				return ReportedMonitor{}, model.ErrInvalidTime
			}
			*d = day
		}
	}
	if v.Start > q.Day || v.End != "" && v.End < q.Day {
		return ReportedMonitor{}, model.ErrInvalidTime
	}
	return v, nil
}

// ReadMonitor 按原请求核对本人获权的六列响应。单券单日，不接受分页参数。
func ReadMonitor(q MonitorQuery, reader io.Reader, p Page) (model.Result[ReportedMonitor], error) {
	scope, err := q.scope()
	if err != nil {
		return model.Result[ReportedMonitor]{}, err
	}
	m := matrix[ReportedMonitor]{source: "meoz.point_monitor", fields: strings.Split(monitorFields, ","), decode: q.decode}
	out, err := m.read(reader, p)
	if out.Meta.Source == "" {
		return out, err
	}
	out.Meta.Coverage.Dates = scope.Dates
	for i := range out.Failures {
		out.Failures[i].Coverage = out.Meta.Coverage
	}
	if len(out.Records) > 0 {
		out.Completeness = model.Partial
		out.Failures = append(out.Failures, model.Failure{Object: "coverage", Instrument: &q.ID, Coverage: out.Meta.Coverage, Err: model.NewError(model.ErrNotCovered, ErrMonitorCoverage)})
	}
	return out, out.Err()
}

var monitorEP = guanchao.NewEndpoint[MonitorQuery, ReportedMonitor]("signal.reported_monitor", MonitorQuery.scope)

// MonitorEndpoint 返回供应商当次记录，不生成正式事件或任何监管名单项。
func MonitorEndpoint() *guanchao.Endpoint[MonitorQuery, ReportedMonitor] {
	ep := *monitorEP
	return &ep
}

// MonitorConfig 仅供已核实 point_monitor、个人研究、后台环境及剩余预算的账户。
// 调用方须统一预留日内、历史两库和其他进程的共享额度。Transport 不得重定向或记录请求体。
type MonitorConfig struct {
	Token     guanchao.TokenSource `json:"-"`
	Windows   []guanchao.HTTPWindow
	Transport http.RoundTripper             `json:"-"`
	Diagnose  func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 隐藏账户配置。
func (MonitorConfig) String() string { return "meoz.MonitorConfig" }

// GoString 隐藏调试输出中的账户配置。
func (c MonitorConfig) GoString() string { return c.String() }

type monitorRequest struct {
	Product string `json:"apiname"`
	Fields  string `json:"fields"`
	Params  struct {
		Symbols string `json:"symbols"`
		End     string `json:"enddate"`
	} `json:"params"`
}

// NewMonitorClient 仅启用日内深圳节点的交易监管产品。与历史库分开，不切站、不重试。
func NewMonitorClient(cfg MonitorConfig, opts ...guanchao.Option) (*guanchao.Client, error) {
	if cfg.Transport == nil {
		return nil, model.ErrInvalidRequest
	}
	h := guanchao.HTTPConfig{Source: Source, Origin: monitorOrigin, Transport: cfg.Transport, Diagnose: cfg.Diagnose, Policy: guanchao.HTTPPolicy{MaxConcurrent: 1, MinInterval: time.Second / 2}}
	auth := guanchao.WithHTTPJSONToken(h, cfg.Token, "apikey", func(r guanchao.HTTPRequest) bool {
		var req monitorRequest
		return r.URL == monitorOrigin+"/api" && strictjson.Decode(r.Body, &req) == nil && req.Product == "point_monitor" && req.Fields == monitorFields && req.Params.Symbols != "" && req.Params.End != ""
	})
	limits := append([]guanchao.HTTPWindow{{Requests: 2, Period: time.Second}, {Requests: 100, Period: 24 * time.Hour}}, cfg.Windows...)
	c := guanchao.NewClient(append([]guanchao.Option{auth, guanchao.WithHTTPQuota(Source, limits...)}, opts...)...)
	var scopes []guanchao.Scope
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE} {
		scope := historyScope
		scope.Venue = venue
		scopes = append(scopes, scope)
	}
	if err := guanchao.RegisterFor(c, MonitorEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, fetchMonitor), guanchao.Local|guanchao.Server|guanchao.Scheduled); err != nil {
		return nil, err
	}
	return c, nil
}

func fetchMonitor(ctx context.Context, q MonitorQuery, cursor string) (guanchao.Page[ReportedMonitor], error) {
	var page guanchao.Page[ReportedMonitor]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	req := monitorRequest{Product: "point_monitor", Fields: monitorFields}
	req.Params.Symbols = q.ID.Code
	req.Params.End = strings.ReplaceAll(string(q.Day), "-", "")
	body, err := json.Marshal(req)
	if err != nil {
		return page, model.ErrInvalidRequest
	}
	r, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodPost, URL: monitorOrigin + "/api", RequireAuth: true, ContentType: "application/json", Body: body})
	if err != nil {
		if r.StatusCode == http.StatusUnprocessableEntity {
			return page, model.NewError(model.ErrInvalidRequest, err)
		}
		return page, err
	}
	at, err := quotereport.Received(r)
	if err != nil {
		return page, err
	}
	out, err := ReadMonitor(q, bytes.NewReader(r.Body), Page{HTTPStatus: r.StatusCode, Collected: at})
	if out.Meta.Source == "" {
		return page, err
	}
	out.Meta.Source, out.Meta.Method = Source, model.MethodOnline
	page.Result = out
	return page, nil
}
