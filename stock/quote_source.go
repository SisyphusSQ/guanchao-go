package stock

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// QuoteRequest 是一个场所的一次快照取页条件。单票路径只接受一个 ID，批量路径
// 的 IDs 为 nil 时取该场所全部股票。Version 是公开版本名，不能填入私有游标。
type QuoteRequest struct {
	Day     model.Date
	Version string
	Venue   model.Venue
	IDs     []model.InstrumentID
}

func cnVenue(v model.Venue) bool {
	return v == model.VenueXSHG || v == model.VenueXSHE || v == model.VenueBJSE
}

func (q QuoteRequest) scope() (guanchao.Scope, error) {
	if !cnVenue(q.Venue) || q.Day.Validate() != nil || !versionName.MatchString(q.Version) || q.IDs != nil && len(q.IDs) == 0 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	seen := make(map[model.InstrumentID]bool, len(q.IDs))
	for _, id := range q.IDs {
		if id.Venue != q.Venue || id.Validate() != nil || id.Asset != model.AssetStock || seen[id] {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		seen[id] = true
	}
	return guanchao.Scope{Market: model.MarketCN, Venue: q.Venue, Asset: model.AssetStock, Granularity: "snapshot",
		Dates: &model.DateRange{Start: q.Day, End: q.Day}}, nil
}

var (
	quoteEndpoint = guanchao.NewEndpoint[QuoteRequest, QuoteInput]("stock.quote", func(q QuoteRequest) (guanchao.Scope, error) {
		if len(q.IDs) != 1 {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
		return q.scope()
	})
	snapshotEndpoint = guanchao.NewEndpoint[QuoteRequest, QuoteInput]("stock.snapshot", QuoteRequest.scope)
)

// QuoteEndpoint 返回单票原始端点，字段核验和换算请使用 QueryQuote。
func QuoteEndpoint() *guanchao.Endpoint[QuoteRequest, QuoteInput] {
	ep := *quoteEndpoint
	return &ep
}

// SnapshotEndpoint 返回分场所快照端点。完整性对账请使用 QuerySnapshot。
func SnapshotEndpoint() *guanchao.Endpoint[QuoteRequest, QuoteInput] {
	ep := *snapshotEndpoint
	return &ep
}

// QuoteObservation 是调用方有权处理的单条原始记录。Delay 只填来源明确声明的时长。
// Precision 留空表示业务时间精度未知。Collected 只记录实际采集时刻。
type QuoteObservation struct {
	QuoteInput
	Collected *model.Instant
	Delay     *time.Duration
	Precision model.TimePrecision
}

// QuoteSet 明确一个场所的返回范围。空 Rows 表示该场所有响应但没有记录。
type QuoteSet struct {
	Venue model.Venue
	Rows  []QuoteObservation
}

type quoteIndex struct {
	ids  []model.InstrumentID
	rows map[model.InstrumentID][]model.Record[QuoteInput]
}

// QuoteSource 以同一份只读数据服务单票和快照。每页按标的分组，重复行不会被覆盖。
type QuoteSource struct {
	meta     model.Provenance
	version  string
	pageSize int
	markets  map[model.Venue]quoteIndex
}

// NewQuoteSource 复制一个业务日的单个公开版本，pageSize 指每页最多查询的标的数。
// 行内 Version 留空时继承该版本。数值和业务时刻在查询时逐行核对。
func NewQuoteSource(name string, day model.Date, version string, pageSize int, sets ...QuoteSet) (*QuoteSource, error) {
	meta := model.Provenance{Source: name, Method: model.MethodCustom, Origin: model.OriginRaw, Precision: model.PrecisionUnknown,
		Coverage: model.Coverage{Market: model.MarketCN, Dates: &model.DateRange{Start: day, End: day}}}
	if meta.Validate() != nil || pageSize < 1 || len(sets) == 0 || !versionName.MatchString(version) {
		return nil, model.ErrInvalidRequest
	}
	s := &QuoteSource{meta: meta, version: version, pageSize: pageSize, markets: make(map[model.Venue]quoteIndex)}
	for _, set := range sets {
		if _, exists := s.markets[set.Venue]; exists || !cnVenue(set.Venue) {
			return nil, model.ErrInvalidRequest
		}
		idx := quoteIndex{rows: make(map[model.InstrumentID][]model.Record[QuoteInput])}
		for _, row := range set.Rows {
			id := row.ID
			if id.Validate() != nil || id.Venue != set.Venue || id.Asset != model.AssetStock || row.Version != "" && row.Version != version {
				return nil, model.ErrInvalidRequest
			}
			row.Version = version
			m := meta
			m.Collected, m.Delay = copyOf(row.Collected), copyOf(row.Delay)
			if row.Precision != "" {
				m.Precision = row.Precision
			}
			if err := m.Validate(); err != nil {
				return nil, model.NewError(model.ErrInvalidRequest, err)
			}
			if idx.rows[id] == nil {
				idx.ids = append(idx.ids, id)
			}
			idx.rows[id] = append(idx.rows[id], model.Record[QuoteInput]{Value: row.QuoteInput.clone(), Meta: &m})
		}
		s.markets[set.Venue] = idx
	}
	return s, nil
}

func (r QuoteInput) clone() QuoteInput {
	r.At, r.Lot = copyOf(r.At), copyOf(r.Lot)
	f := &r.Fields
	for _, v := range []**model.Value{&f.Last, &f.PreviousClose, &f.Open, &f.High, &f.Low, &f.Change, &f.ChangeRate,
		&f.Volume, &f.Amount, &f.Turnover, &f.UpperLimit, &f.LowerLimit, &f.PETTM, &f.PB} {
		if *v != nil {
			*v = copyOf(*v)
			(*v).Number = copyOf((*v).Number)
		}
	}
	return r
}

// Register 在客户端按场所注册两条 MethodCustom 路径。调用方应在开始查询前完成注册。
func (s *QuoteSource) Register(c *guanchao.Client) error {
	return s.RegisterFor(c, guanchao.Local)
}

// RegisterFor 指定同版自备单券和快照共同允许的环境。两者都须已核准。
func (s *QuoteSource) RegisterFor(c *guanchao.Client, env guanchao.Environment) error {
	if s == nil || c == nil || len(s.markets) == 0 {
		return model.ErrInvalidRequest
	}
	// 两条路径必须指向同一份快照。预先识别已占用的第二条路径，
	// 避免顺序注册时第一条成功、第二条冲突而留下混用的版本。
	for _, existing := range c.Capabilities(s.meta.Source) {
		if _, ok := s.markets[existing.Scope.Venue]; ok && existing.Method == model.MethodCustom &&
			existing.Name == "stock.snapshot" && existing.Scope.Asset == model.AssetStock && existing.Scope.Granularity == "snapshot" {
			return model.ErrInvalidRequest
		}
	}
	var scopes []guanchao.Scope
	for _, venue := range slices.Sorted(maps.Keys(s.markets)) {
		q := QuoteRequest{Day: s.meta.Coverage.Dates.Start, Version: s.version, Venue: venue}
		scope, err := q.scope()
		if err != nil {
			return err
		}
		scopes = append(scopes, scope)
	}
	if err := guanchao.RegisterFor(c, QuoteEndpoint(), s.meta.Source, s.meta.Method, scopes, s, env); err != nil {
		return err
	}
	return guanchao.RegisterFor(c, SnapshotEndpoint(), s.meta.Source, s.meta.Method, scopes, s, env)
}

// FetchPage 按本次查询的 ID 顺序或本地快照中的首现顺序分页。
func (s *QuoteSource) FetchPage(ctx context.Context, q QuoteRequest, cursor string) (guanchao.Page[QuoteInput], error) {
	var page guanchao.Page[QuoteInput]
	if err := ctx.Err(); err != nil {
		return page, err
	}
	if s == nil || len(s.markets) == 0 {
		return page, model.ErrInvalidRequest
	}
	if _, err := q.scope(); err != nil {
		return page, err
	}
	n, err := guanchao.PageNumber(cursor)
	if err != nil {
		return page, err
	}
	page.Result.Meta = s.meta
	page.Result.Meta.Coverage.Dates = copyOf(s.meta.Coverage.Dates)
	idx, ok := s.markets[q.Venue]
	if !ok || q.Version != s.version || q.Day != s.meta.Coverage.Dates.Start {
		page.Result.Completeness = model.NotCovered
		return page, nil
	}
	ids := q.IDs
	if ids == nil {
		ids = idx.ids
	}
	if n > 1 && (len(ids) == 0 || n-1 > (len(ids)-1)/s.pageSize) {
		return guanchao.Page[QuoteInput]{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	start := (n - 1) * s.pageSize
	end := start + min(s.pageSize, len(ids)-start)
	page.Info = guanchao.PageInfo{Number: n, More: end < len(ids), Snapshot: s.version}
	for _, id := range ids[start:end] {
		if err := ctx.Err(); err != nil {
			return guanchao.Page[QuoteInput]{}, err
		}
		for _, r := range idx.rows[id] {
			m := *r.Meta
			m.Delay, m.Collected, m.Coverage.Dates = copyOf(m.Delay), copyOf(m.Collected), copyOf(m.Coverage.Dates)
			page.Result.Records = append(page.Result.Records, model.Record[QuoteInput]{Value: r.Value.clone(), Meta: &m})
		}
	}
	page.Result.Completeness = model.Complete
	return page, nil
}
