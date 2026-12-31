package sparkdata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const haltOperation = "StockHaltResume"

// ErrHaltHistory 表示单页未证明停复牌历史、正式公告修订与实际恢复时点。
var ErrHaltHistory = errors.New("sparkdata: unverified halt history")

// HaltQuery 只请求已经核实身份、代码有效期和产品权限的单只人民币普通股。
// Dates 为查询区间。Page 从 1 起，Size 为 1 至 2000。北市存量换码前
// 只有核准为原生发行的 920 代码才设置 Original920。
type HaltQuery struct {
	ID          model.InstrumentID
	Dates       model.DateRange
	Page, Size  int
	Original920 bool
}

func (q HaltQuery) describe() (gc.Scope, error) {
	if q.ID.Validate() != nil || q.Dates.Validate() != nil || q.Page < 1 || q.Size < 1 || q.Size > 2000 {
		return gc.Scope{}, model.ErrInvalidRequest
	}
	if last, err := q.Dates.Start.AddDays(3659); err == nil && q.Dates.End > last {
		return gc.Scope{}, model.ErrInvalidRequest
	}
	if !q.validCode() {
		return gc.Scope{}, model.ErrUnsupported
	}
	s := scope(q.ID.Venue)
	s.Dates = &q.Dates
	return s, nil
}

func (q HaltQuery) validCode() bool {
	if ashare.InSHSZRange(q.ID) {
		return !q.Original920
	}
	c := q.ID.Code
	if q.ID.Market != model.MarketCN || q.ID.Asset != model.AssetStock || q.ID.Venue != model.VenueBJSE || len(c) != 6 || strings.Trim(c, "0123456789") != "" {
		return false
	}
	if strings.HasPrefix(c, "920") {
		return q.Dates.Start >= "2025-10-09" || q.Original920 && q.Dates.Start >= "2024-05-30"
	}
	old := strings.HasPrefix(c, "43") || strings.HasPrefix(c, "83") || strings.HasPrefix(c, "87")
	return old && !q.Original920 && q.Dates.Start >= "2021-11-15" && q.Dates.End < "2025-10-09"
}

// ReportedHalt 保留单条停复牌原报。Object 是原始内码，Symbol 是股票代码。
// 天数的单位均为天，CalendarDays 为自然日，TradingDays 为交易日。
// 空日期或 nil 表示未提供。GeneratedAt 为网关生成时间，不能作为公告时间。
type ReportedHalt struct {
	ID                        model.InstrumentID
	Symbol, Zone              string
	Object, Name, Reason      *string
	Halted, Resumed           model.Date `json:",omitempty"`
	CalendarDays, TradingDays *int64
	Page, Row                 int
	Schema, GeneratedAt       string
}

var haltsEP = gc.NewEndpoint[HaltQuery, ReportedHalt]("security.reported_halts", HaltQuery.describe)

// HaltEndpoint 只取当次的一页原报，不生成停复牌公告或交易状态。
func HaltEndpoint() *gc.Endpoint[HaltQuery, ReportedHalt] { ep := *haltsEP; return &ep }

// NewHaltClient 仅注册 StockHaltResume。须已获本人基础行情中的该产品及环境权益。
// 与增发、两融分开授权。额外账户窗口从 Config.Windows 传入。
func NewHaltClient(cfg Config, opts ...gc.Option) (*gc.Client, error) {
	c, err := newClient(cfg, haltOperation, opts...)
	if err != nil {
		return nil, err
	}
	scopes := []gc.Scope{scope(model.VenueXSHG), scope(model.VenueXSHE), scope(model.VenueBJSE)}
	if err := gc.RegisterFor(c, HaltEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, fetchHalts), gc.Local|gc.Server|gc.Scheduled); err != nil {
		return nil, err
	}
	return c, nil
}

func fetchHalts(ctx context.Context, q HaltQuery, cursor string) (gc.Page[ReportedHalt], error) {
	var page gc.Page[ReportedHalt]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, gc.ErrCursor)
	}
	params := map[string]any{"stockObject": []string{stockSymbol(q.ID)}, "beginDate": q.Dates.Start, "endDate": q.Dates.End, "pageNo": strconv.Itoa(q.Page), "pageSize": strconv.Itoa(q.Size)}
	envelope, rows, at, err := request(ctx, haltOperation, params)
	if err != nil {
		return page, err
	}
	cov := model.Coverage{Market: q.ID.Market, Dates: &q.Dates}
	out := &page.Result
	out.Meta = model.Provenance{Source: Source, Origin: model.OriginRaw, Method: model.MethodOnline, Collected: &at, Coverage: cov, Precision: model.PrecisionDate}
	if len(rows) == 0 {
		out.Completeness = model.NotCovered
		return page, nil
	}
	contract := envelope.Meta.Contract
	if contract.Currency != "" && contract.Currency != "CNY" {
		return gc.Page[ReportedHalt]{}, model.ErrInvalidCurrency
	}
	if contract.label != "" && contract.label != "per_operation_schema" {
		return gc.Page[ReportedHalt]{}, model.ErrUnitMismatch
	}
	for _, field := range []string{"haltcalendardays", "halttradingdays"} {
		switch strings.ToLower(contract.fields[field]) {
		case "", "day", "days", "天":
		default:
			return gc.Page[ReportedHalt]{}, model.ErrUnitMismatch
		}
	}
	fail := func(object string, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, model.Failure{Instrument: &q.ID, Object: object, Coverage: cov, Err: model.NewError(kind, cause)})
	}
	for i, row := range rows[:min(q.Size, len(rows))] {
		if err := ctx.Err(); err != nil {
			return gc.Page[ReportedHalt]{}, err
		}
		v, err := q.readHalt(row)
		object := fmt.Sprintf("row.%d", i+1)
		if err != nil {
			kind := model.ErrData
			if errors.Is(err, model.ErrProtocol) {
				kind = model.ErrProtocol
			}
			fail(object, kind, err)
			continue
		}
		v.Page, v.Row = q.Page, i+1
		v.Schema, v.GeneratedAt = envelope.Meta.Schema, envelope.Meta.Generated
		out.Records = append(out.Records, model.Record[ReportedHalt]{Value: v})
		if v.Halted == "" || v.Resumed == "" || v.Reason == nil || v.CalendarDays == nil || v.TradingDays == nil {
			fail(object, model.ErrNotCovered, nil)
		}
	}
	fail("history", model.ErrNotCovered, ErrHaltHistory)
	if len(rows) >= q.Size || q.Page > 1 {
		fail("page", model.ErrNotCovered, gc.ErrTruncated)
	}
	out.Completeness = model.Partial
	if len(out.Records) == 0 {
		out.Completeness = model.Failed
	}
	return page, nil
}

func (q HaltQuery) readHalt(row json.RawMessage) (ReportedHalt, error) {
	var fields struct {
		StockCode, StockName, StockObject, HaltReason           *string
		HaltDate, ResumeDate, HaltCalendarDays, HaltTradingDays *string
	}
	v := ReportedHalt{ID: q.ID, Zone: "Asia/Shanghai"}
	if strictjson.DecodeExtensible(row, &fields) != nil {
		return v, model.ErrProtocol
	}
	code := fields.StockCode
	if code == nil || *code != q.ID.Code && *code != stockSymbol(q.ID) {
		return v, model.ErrInvalidInstrumentID
	}
	v.Symbol = *code
	v.Object, v.Name, v.Reason = fields.StockObject, fields.StockName, fields.HaltReason
	if v.Reason != nil && strings.TrimSpace(*v.Reason) == "" {
		v.Reason = nil
	}
	for _, f := range []struct {
		text *string
		dst  *model.Date
	}{{fields.HaltDate, &v.Halted}, {fields.ResumeDate, &v.Resumed}} {
		if text := f.text; text != nil && *text != "" {
			d, err := model.ParseDate(*text)
			if err != nil {
				return v, model.ErrInvalidTime
			}
			*f.dst = d
		}
	}
	// 开始或恢复可以在查询区间外，不截短原报。只有一端时需能定位到查询范围。
	switch {
	case v.Halted == "":
		if !q.Dates.Contains(v.Resumed) {
			return v, model.ErrInvalidTime
		}
	case v.Resumed == "":
		if !q.Dates.Contains(v.Halted) {
			return v, model.ErrInvalidTime
		}
	case v.Resumed < v.Halted || v.Resumed < q.Dates.Start || v.Halted > q.Dates.End:
		return v, model.ErrInvalidTime
	}
	for _, f := range []struct {
		text *string
		dst  **int64
	}{{fields.HaltCalendarDays, &v.CalendarDays}, {fields.HaltTradingDays, &v.TradingDays}} {
		if s := f.text; s != nil && *s != "" {
			n, err := strconv.ParseInt(*s, 10, 64)
			if err != nil || n < 0 {
				return v, model.ErrInvalidValue
			}
			*f.dst = &n
		}
	}
	return v, nil
}
