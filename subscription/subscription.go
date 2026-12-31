// Package subscription 管理调用方显式建立的单条原生推送连接。
// 分页 Stream、定时轮询及离线回放均不会自动注册为推送。
package subscription

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"sync"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Path 声明一个可订阅的频道及证券范围，实际权限仍由产品和回执决定。
type Path struct {
	Source       string
	Topic        string
	Market       model.Market
	Venue        model.Venue
	Asset        model.AssetClass
	Environments guanchao.Environment
}

// Request 只订阅一个来源和频道。跨场所时逐只检查，禁止空范围和重复身份。
type Request struct {
	Source      string
	Topic       string
	IDs         []model.InstrumentID
	Environment guanchao.Environment
	Use         admission.Use
}

// Phase 标识来源声明的初始快照或增量，不能区分时用 Unknown。
type Phase string

const (
	Snapshot Phase = "snapshot"
	Update   Phase = "update"
	Unknown  Phase = "unknown"
)

// Event 是一个标的的一次原生通知。At 和 TradingDay 由来源和场所规则确定，
// 未知时分别留空，不能用 Collected 代替。Value 保留原始单位和缺报原因。
type Event[T any] struct {
	Topic        string
	ID           model.InstrumentID
	OriginalCode string
	Phase        Phase
	Zone         string
	At           *model.Instant
	TradingDay   model.Date `json:",omitempty"`
	Meta         model.Provenance
	Value        T
}

// Connection 由适配器在握手后交给 SDK。Confirmed 仅含收到成功回执的标的。
// Read 按协议顺序返回事件，错误会终止会话。Close 须支持与 Read 并发，
// 在有限时间内退订、打断读取并释放底层资源。建立失败由适配器清理。
type Connection[T any] struct {
	Confirmed []model.InstrumentID
	Read      func() (Event[T], error)
	Close     func() error
}

// Connect 处理认证、握手和初始回执。完成前响应 ctx 取消。
type Connect[T any] func(ctx context.Context, request Request) (Connection[T], error)

// Provider 仅保存原生推送声明及建连方法，创建和发现都不联网。
type Provider[T any] struct {
	paths   []Path
	connect Connect[T]
	check   func(Request) error
}

var publicName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,63}$`)

const online = guanchao.Local | guanchao.Server | guanchao.Scheduled

// NewProvider 注册调用方有权提供的原生推送。内置来源须使用对应专用构造函数。
func NewProvider[T any](paths []Path, connect Connect[T]) (*Provider[T], error) {
	if connect == nil || len(paths) == 0 {
		return nil, model.ErrInvalidRequest
	}
	for _, p := range paths {
		if !publicName.MatchString(p.Source) || !publicName.MatchString(p.Topic) || builtin.ReservedASCII(p.Source) ||
			model.ValidateMarketVenue(p.Market, p.Venue) != nil || p.Asset.Validate() != nil ||
			p.Environments == 0 || p.Environments & ^online != 0 {
			return nil, model.ErrInvalidRequest
		}
	}
	return &Provider[T]{paths: slices.Clone(paths), connect: connect}, nil
}

// Paths 返回独立声明副本。空列表表示没有原生订阅能力。
func (p *Provider[T]) Paths() []Path {
	if p == nil {
		return nil
	}
	return slices.Clone(p.paths)
}

// Check 仅检查本地声明和输入，不读取凭据，不建立连接。
func (p *Provider[T]) Check(q Request) error {
	if len(q.IDs) == 0 || !publicName.MatchString(q.Source) || !publicName.MatchString(q.Topic) ||
		q.Environment == 0 || q.Environment & ^online != 0 {
		return model.ErrInvalidRequest
	}
	if p == nil || p.connect == nil {
		return model.ErrUnsupported
	}
	seen := make(map[model.InstrumentID]bool, len(q.IDs))
	for _, id := range q.IDs {
		if id.Validate() != nil || seen[id] {
			return model.ErrInvalidRequest
		}
		seen[id] = true
		if !slices.ContainsFunc(p.paths, func(v Path) bool {
			return v.Source == q.Source && v.Topic == q.Topic && v.Market == id.Market && v.Venue == id.Venue && v.Asset == id.Asset && v.Environments&q.Environment == q.Environment
		}) {
			return model.ErrUnsupported
		}
	}
	if p.check != nil {
		return p.check(q)
	}
	return nil
}

// Receipt 是握手结束时的回执。Missing 表示未获确认，不能推断为无行情。
type Receipt struct {
	Confirmed []model.InstrumentID
	Missing   []model.InstrumentID
}

func confirm(ids, acknowledged []model.InstrumentID) (Receipt, map[model.InstrumentID]bool, error) {
	members := make(map[model.InstrumentID]bool, len(ids))
	for _, id := range ids {
		members[id] = false
	}
	for _, id := range acknowledged {
		if seen, ok := members[id]; !ok || seen {
			return Receipt{}, nil, model.ErrProtocol
		}
		members[id] = true
	}
	var r Receipt
	for _, id := range ids {
		if members[id] {
			r.Confirmed = append(r.Confirmed, id)
		} else {
			r.Missing = append(r.Missing, id)
		}
	}
	if len(r.Missing) > 0 {
		if len(r.Confirmed) > 0 {
			return r, nil, model.NewError(model.ErrPartial, model.ErrNotCovered)
		}
		return r, nil, model.ErrNotCovered
	}
	return r, members, nil
}

// Subscription 独占一条连接。只允许一个读取者，其他协程可以随时 Close。
type Subscription[T any] struct {
	ctx           context.Context
	source, topic string
	members       map[model.InstrumentID]bool
	conn          Connection[T]
	mu            sync.Mutex
	lastZone      string
	once          sync.Once
	stop          func() bool
	closing       chan struct{}
	closed        chan struct{}
	err           error
}

// Subscribe 在收到全部确认后交出会话。部分确认返回回执和错误并释放连接，
// 不保留调用方可能忽略的活动子集。ctx 控制整个生命周期。
func (p *Provider[T]) Subscribe(ctx context.Context, q Request) (*Subscription[T], Receipt, error) {
	if err := p.Check(q); err != nil {
		return nil, Receipt{}, err
	}
	if err := ctx.Err(); err != nil {
		return nil, Receipt{}, err
	}
	ids := q.IDs
	q.IDs = slices.Clone(ids)
	conn, err := p.connect(ctx, q)
	r, members, ackErr := confirm(ids, conn.Confirmed)
	if err != nil {
		return nil, r, err
	}
	if conn.Close == nil {
		return nil, r, model.ErrProtocol
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	} else if ackErr != nil {
		err = ackErr
	} else if conn.Read == nil {
		err = model.ErrProtocol
	}
	if err != nil {
		return nil, r, errors.Join(err, conn.Close())
	}
	s := &Subscription[T]{ctx: ctx, source: q.Source, topic: q.Topic, members: members, conn: conn, closing: make(chan struct{}), closed: make(chan struct{})}
	s.stop = context.AfterFunc(ctx, s.shutdown)
	return s, r, nil
}

var (
	// ErrClosed 表示主动退订或已终止，调用 Next 不会重新建立连接。
	ErrClosed = errors.New("subscription closed")
	// ErrReading 提示另一个读取者正在消费。不会排队或中断已有读取者。
	ErrReading = errors.New("subscription read in progress")
)

// Next 读取一条通知，不额外建立队列。取消或底层失败后自动关闭。
func (s *Subscription[T]) Next() (Event[T], error) {
	var zero Event[T]
	if !s.mu.TryLock() {
		return zero, ErrReading
	}
	defer s.mu.Unlock()
	return s.next()
}

// next 由持有唯一读取权的 Next 或 Buffer 调用。
func (s *Subscription[T]) next() (Event[T], error) {
	var zero Event[T]
	if err := s.ended(); err != nil {
		return zero, err
	}
	e, err := s.conn.Read()
	if end := s.ended(); end != nil {
		return zero, errors.Join(end, err)
	}
	if err == nil && !s.valid(e) {
		err = model.ErrInvalidResult
	}
	if err != nil {
		return zero, errors.Join(err, s.Close())
	}
	return e, nil
}

func (s *Subscription[T]) valid(e Event[T]) bool {
	m := e.Meta
	if !s.members[e.ID] || e.OriginalCode == "" || e.Topic != s.topic || m.Source != s.source ||
		m.Validate() != nil || m.Coverage.Market != e.ID.Market || m.Collected == nil ||
		(m.Method != model.MethodOnline && m.Method != model.MethodCustom) ||
		(e.Phase != Snapshot && e.Phase != Update && e.Phase != Unknown) || e.Zone == "" {
		return false
	}
	// 读取者串行检查最近的场所时区，避免逐事件重读时区文件。
	// 仅借接收时刻校验名称，不用其日期补交易日。
	if e.Zone != s.lastZone {
		if _, err := model.DateAt(m.Collected.Time(), e.Zone); err != nil {
			return false
		}
		s.lastZone = e.Zone
	}
	if e.At != nil && (e.At.String() == "" || m.Coverage.Times != nil && !m.Coverage.Times.Contains(e.At.Time())) {
		return false
	}
	if e.TradingDay != "" && (e.TradingDay.Validate() != nil || m.Coverage.Dates != nil && !m.Coverage.Dates.Contains(e.TradingDay)) {
		return false
	}
	return true
}

func (s *Subscription[T]) ended() error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	select {
	case <-s.closing:
		return ErrClosed
	default:
		return nil
	}
}

// Done 在连接实际释放后关闭，调用方只读。
func (s *Subscription[T]) Done() <-chan struct{} { return s.closed }

func (s *Subscription[T]) shutdown() {
	s.once.Do(func() {
		close(s.closing)
		s.err = s.conn.Close()
		close(s.closed)
	})
}

// Close 退订并等待连接释放。多次调用返回同一释放结果，不再次发送退订。
func (s *Subscription[T]) Close() error {
	s.stop()
	s.shutdown()
	return s.err
}
