// Package ashareminute 供获权个人在本机读取 neigezhu 的沪深北股票分钟研究快照。
// 只接受指定版本的单股 Parquet。09:30 单列，不补入首分钟或推断竞价区间。
package ashareminute

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"net/http"
	"regexp"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

const (
	// Source 是本模块在根 SDK 中的内置来源名。
	Source = "ashareminute"
	// Revision 是研究快照的固定提交。每只股票另核对单件文件摘要。
	Revision = "ba589a11534825044fe5a6b84838f50ba8d8d188"
)

// Request 指定已确认证券身份、人民币计价、上市范围、历史日期和使用权的单股文件。
// SHA256 可指定已核实的 64 位十六进制文件摘要，留空时从固定提交的 Hub 元数据读取。
// Calendar 使用场所日历（如 cn.Plan）或已核实的 09:30–11:30、13:00–15:00 两段分桶。
// Halted 仅填已核实的全天停牌日及依据。
type Request struct {
	ID       model.InstrumentID
	SHA256   string
	Dates    model.DateRange
	Calendar *calendar.Calendar
	Halted   map[model.Date]string
	Use      admission.Use
}

// Client 串行读取公开快照，按实例限制请求间隔。不注册账号、不读环境代理或凭据。
type Client struct {
	catalog   admission.Catalog
	transport http.RoundTripper
	gate      chan struct{}
	last      time.Time
}

// NewClient 保留传入的准入快照。使用 admission.Builtin() 或按需停用后的副本。
// 构造阶段不会联网。零值清单禁止联网。
func NewClient(catalog admission.Catalog) *Client {
	return &Client{catalog: catalog, transport: &http.Transport{DisableKeepAlives: true}, gate: make(chan struct{}, 1)}
}

// Observation 是来源在 09:30 单列的一条观察值，保留原始标签、四价和量额。
// Input 复用未复权字段结构，不代表独立日线，也不假设只含集合竞价。
type Observation struct {
	At    model.Instant
	Input stock.DailyInput
}

// Snapshot 只在调用者内存中持有所选日期数据。At0930 不参与分钟合成。
// QueryBars 和 Aggregate 可对不同子区间重复调用，不再联网。
type Snapshot struct {
	At0930 []Observation `json:"-"`
	// Missing0930 列出应报日无 09:30 观察的日期，不根据首分钟推定原因或补行。
	Missing0930 []model.Date `json:"-"`
	client      *guanchao.Client
	sel         guanchao.Selection
	query       stock.BarRequest
}

var beijing = regexp.MustCompile("^920[0-9]{3}$")

func exchange(id model.InstrumentID) string {
	if ashare.InSHSZRange(id) {
		if id.Venue == model.VenueXSHG {
			return "SH"
		}
		return "SZ"
	}
	if id.Market == model.MarketCN && id.Venue == model.VenueBJSE && id.Asset == model.AssetStock && beijing.MatchString(id.Code) {
		return "BJ"
	}
	return ""
}

// Open 按给定市场、用途、摘要和日期核验一个单股文件。仅获取一次，不重试。
// 快照截至 2026-08-07 盘中，故最后可选完整日期为 2026-08-06。
func (c *Client) Open(ctx context.Context, r Request) (*Snapshot, error) {
	if c == nil || c.gate == nil || r.Calendar == nil {
		return nil, model.ErrInvalidRequest
	}
	ex := exchange(r.ID)
	if ex == "" {
		return nil, model.ErrUnsupported
	}
	if r.Dates.Validate() != nil || r.Calendar.Info().Zone != "Asia/Shanghai" {
		return nil, model.ErrInvalidRequest
	}
	digest, err := hex.DecodeString(r.SHA256)
	if err != nil || len(digest) != 0 && len(digest) != sha256.Size {
		return nil, model.ErrInvalidRequest
	}
	if r.Dates.Start < "2010-01-04" || r.Dates.End > "2026-08-06" {
		return nil, model.ErrNotCovered
	}
	s := &Snapshot{
		client: guanchao.NewClient(guanchao.WithCatalog(c.catalog)),
		sel:    guanchao.Selection{Source: Source, Method: model.MethodOnline, Use: r.Use},
		query: stock.BarRequest{
			ID: r.ID, Period: stock.Minute1, Dates: r.Dates, Calendar: r.Calendar,
			Halted: maps.Clone(r.Halted), AsOf: time.Now(),
		},
	}
	p := &provider{}
	scope := guanchao.Scope{Market: r.ID.Market, Venue: r.ID.Venue, Asset: r.ID.Asset, Granularity: string(stock.Minute1), Dates: &r.Dates}
	if err := guanchao.Register(s.client, stock.BarEndpoint(), Source, model.MethodOnline, []guanchao.Scope{scope}, builtin.Bind(Source, model.MethodOnline, p.fetch)); err != nil {
		return nil, err
	}
	if err := guanchao.Check(s.client, stock.BarEndpoint(), s.sel, s.query); err != nil {
		return nil, err
	}
	days, err := sessions(ctx, &s.query)
	if err != nil {
		return nil, err
	}
	body, err := c.download(ctx, ex+"/"+r.ID.Code, digest)
	if err != nil {
		return nil, err
	}
	p.collected, err = model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	p.days = days
	s.At0930, s.Missing0930, err = read(ctx, body, r.ID, ex, r.Dates, days)
	if err != nil {
		return nil, err
	}
	return s, nil
}

// QueryBars 读取两个交易时段中的原生 1 分钟记录。单列的 09:30 见 Snapshot.At0930。
func (s *Snapshot) QueryBars(ctx context.Context, dates model.DateRange) (stock.BarResult, error) {
	q, err := s.request(dates)
	if err != nil {
		return stock.BarResult{}, err
	}
	return stock.QueryBars(ctx, s.client, s.sel, q)
}

// Aggregate 从所选子区间的原生 1 分钟输入合成 5、15、30 或 60 分钟。
// 不支持把未含 09:30 单列观察值的分钟序列当作全日输入计算周线或月线。
func (s *Snapshot) Aggregate(ctx context.Context, dates model.DateRange, period stock.Period) (stock.BarResult, error) {
	switch period {
	case stock.Minute5, stock.Minute15, stock.Minute30, stock.Minute60:
	default:
		return stock.BarResult{}, model.ErrUnsupported
	}
	q, err := s.request(dates)
	if err != nil {
		return stock.BarResult{}, err
	}
	q.Period = period
	return stock.Aggregate(ctx, s.client, s.sel, q, stock.Minute1)
}

func (s *Snapshot) request(dates model.DateRange) (stock.BarRequest, error) {
	if s == nil || s.client == nil || dates.Validate() != nil {
		return stock.BarRequest{}, model.ErrInvalidRequest
	}
	q := s.query
	if !q.Dates.Contains(dates.Start) || !q.Dates.Contains(dates.End) {
		return stock.BarRequest{}, model.ErrNotCovered
	}
	q.Dates = dates
	q.Halted = maps.Clone(q.Halted)
	maps.DeleteFunc(q.Halted, func(date model.Date, _ string) bool { return !dates.Contains(date) })
	return q, nil
}
