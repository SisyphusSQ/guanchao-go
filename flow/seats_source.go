package flow

import (
	"context"
	"maps"
	"slices"
	"strconv"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// BoardRequest 查询一个场所的原始披露。ID 零值表示整个场所。
// 截止时点、事实核对与过滤由 QuerySeats 和 QueryLeaders 在取页后处理。
type BoardRequest struct {
	Venue model.Venue
	Dates model.DateRange
	ID    model.InstrumentID
}

func (q BoardRequest) single() bool { return q.ID != (model.InstrumentID{}) }

func (q BoardRequest) scope() (guanchao.Scope, error) {
	if !validVenue(q.Venue) || q.Dates.Validate() != nil ||
		q.single() && (q.ID.Validate() != nil || q.ID.Asset != model.AssetStock || q.ID.Venue != q.Venue) {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return guanchao.Scope{Market: model.MarketCN, Venue: q.Venue, Asset: model.AssetStock, Granularity: "day", Dates: &q.Dates}, nil
}

func (q BoardRequest) matches(k BoardKey) bool {
	return k.ID.Venue == q.Venue && (!q.single() || q.ID == k.ID) && q.Dates.Contains(k.Period.End)
}

func boardEndpoint(name string, single bool) *guanchao.Endpoint[BoardRequest, BoardInput] {
	return guanchao.NewEndpoint[BoardRequest, BoardInput](name, func(q BoardRequest) (guanchao.Scope, error) {
		if q.single() != single {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		return q.scope()
	})
}

var (
	seatsEndpoint   = boardEndpoint("flow.seats", true)
	leadersEndpoint = boardEndpoint("flow.leaders", false)
)

// SeatsEndpoint 返回单个标的的原始席位端点。
func SeatsEndpoint() *guanchao.Endpoint[BoardRequest, BoardInput] { ep := *seatsEndpoint; return &ep }

// LeadersEndpoint 返回整个场所的原始榜单端点。
func LeadersEndpoint() *guanchao.Endpoint[BoardRequest, BoardInput] {
	ep := *leadersEndpoint
	return &ep
}

// BoardSeries 是一个场所的自备原始资料。Dates 限定上榜截止日。
// 只有能证明覆盖上述全部榜单时才标记 Complete，个别披露摘录保持 false。
type BoardSeries struct {
	Venue    model.Venue
	Dates    model.DateRange
	Complete bool
	Rows     []BoardInput
}

// LeaderSource 从同一份只读资料提供市场和单票两个查询入口。
type LeaderSource struct {
	meta     model.Provenance
	pageSize int
	series   map[model.Venue]BoardSeries
}

// NewLeaderSource 复制已获权的原始资料。pageSize 按榜单片段数计。
func NewLeaderSource(name string, pageSize int, series ...BoardSeries) (*LeaderSource, error) {
	meta := model.Provenance{Source: name, Method: model.MethodCustom, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: model.MarketCN}}
	if meta.Validate() != nil || pageSize < 1 || len(series) == 0 {
		return nil, model.ErrInvalidRequest
	}
	s := &LeaderSource{meta: meta, pageSize: pageSize, series: make(map[model.Venue]BoardSeries)}
	for _, part := range series {
		if _, ok := s.series[part.Venue]; ok || !validVenue(part.Venue) || part.Dates.Validate() != nil {
			return nil, model.ErrInvalidRequest
		}
		part.Rows = slices.Clone(part.Rows)
		for i, row := range part.Rows {
			if !row.Key.valid() || row.Key.ID.Venue != part.Venue || !part.Dates.Contains(row.Key.Period.End) {
				return nil, model.ErrInvalidRequest
			}
			part.Rows[i] = row.clone()
		}
		s.series[part.Venue] = part
	}
	return s, nil
}

func copyOf[T any](v *T) *T {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

func copyValue(v *model.Value) *model.Value {
	if v == nil {
		return nil
	}
	c := *v
	c.Number = copyOf(v.Number)
	return &c
}

func (a Amounts) clone() Amounts {
	return Amounts{Buy: copyValue(a.Buy), Sell: copyValue(a.Sell), ReportedNet: copyValue(a.ReportedNet)}
}

func (b BoardInput) clone() BoardInput {
	b.Published.At = copyOf(b.Published.At)
	b.TradingAmount, b.TradingVolume = copyValue(b.TradingAmount), copyValue(b.TradingVolume)
	if b.Institutions != nil {
		a := b.Institutions.clone()
		b.Institutions = &a
	}
	b.Seats = slices.Clone(b.Seats)
	for i, row := range b.Seats {
		b.Seats[i].Amounts = row.Amounts.clone()
	}
	return b
}

// Register 在查询前为每个场所注册两条自备资料路径。
func (s *LeaderSource) Register(c *guanchao.Client) error {
	if s == nil || c == nil || len(s.series) == 0 {
		return model.ErrInvalidRequest
	}
	// 预查第二条路径，避免先注册单票后发现市场端点已被占用。
	for _, old := range c.Capabilities(s.meta.Source) {
		if _, ok := s.series[old.Scope.Venue]; ok && old.Method == s.meta.Method && old.Name == "flow.leaders" &&
			old.Scope.Asset == model.AssetStock && old.Scope.Granularity == "day" {
			return model.ErrInvalidRequest
		}
	}
	var scopes []guanchao.Scope
	for _, v := range slices.Sorted(maps.Keys(s.series)) {
		req := BoardRequest{Venue: v, Dates: s.series[v].Dates}
		scope, err := req.scope()
		if err != nil {
			return err
		}
		scopes = append(scopes, scope)
	}
	if err := guanchao.Register(c, SeatsEndpoint(), s.meta.Source, s.meta.Method, scopes, s); err != nil {
		return err
	}
	return guanchao.Register(c, LeadersEndpoint(), s.meta.Source, s.meta.Method, scopes, s)
}

// FetchPage 仅按标的和截止日选取原始行。遇到部分覆盖在最后一页报告，保留已读各页。
func (s *LeaderSource) FetchPage(ctx context.Context, q BoardRequest, cursor string) (guanchao.Page[BoardInput], error) {
	var page guanchao.Page[BoardInput]
	if err := ctx.Err(); err != nil {
		return page, err
	}
	if s == nil || len(s.series) == 0 {
		return page, model.ErrInvalidRequest
	}
	if _, err := q.scope(); err != nil {
		return page, err
	}
	start, err := guanchao.PageNumber(cursor)
	if err != nil {
		return page, err
	}
	page.Result.Meta = s.meta
	page.Result.Meta.Coverage.Dates = &q.Dates
	part, ok := s.series[q.Venue]
	if !ok || !part.Dates.Contains(q.Dates.Start) || !part.Dates.Contains(q.Dates.End) {
		page.Result.Completeness = model.NotCovered
		return page, nil
	}
	if start > 1 && start > len(part.Rows) {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	page.Result.Completeness = model.Complete
	// 游标指向下一条匹配记录的原始行号，避免逐页重扫全部历史。
	for i := start - 1; i < len(part.Rows); i++ {
		if err := ctx.Err(); err != nil {
			return guanchao.Page[BoardInput]{}, err
		}
		row := part.Rows[i]
		if !q.matches(row.Key) {
			continue
		}
		if len(page.Result.Records) == s.pageSize {
			page.Next = strconv.Itoa(i + 1)
			return page, nil
		}
		page.Result.Records = append(page.Result.Records, model.Record[BoardInput]{Value: row.clone()})
	}
	if !part.Complete {
		page.Result.Completeness = model.Partial
		page.Result.Failures = []model.Failure{{Coverage: page.Result.Meta.Coverage, Object: string(q.Venue), Err: model.NewError(model.ErrNotCovered, ErrBoardCoverage)}}
	}
	return page, nil
}
