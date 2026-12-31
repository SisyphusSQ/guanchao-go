package derivative

import (
	"cmp"
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// FutureTick 是有权使用的一条具体合约报价。At 是行情时刻，Available 是本版实际可用时刻。
// Last 为最新成交价，Bid 与 Ask 为买一、卖一。各数量以手计，nil 表示未提供。
// VolumeLots 是当交易日累计成交，OpenInterestLots 是该时点持仓，均须注明统计口径。
type FutureTick struct {
	Key              Key
	At, Available    model.Instant
	Reference        string
	PriceUnit        string
	Last, Bid, Ask   *model.Decimal
	BidLots, AskLots *model.Decimal
	VolumeLots       *model.Decimal
	OpenInterestLots *model.Decimal
	VolumeBasis      Counting
	PositionBasis    Counting
}

// SnapshotQuery 取截至 AsOf 已知的最近报价。MaxAge 为允许的最大报价年龄，零表示不作时效承诺。
type SnapshotQuery struct {
	Key    Key
	AsOf   time.Time
	MaxAge time.Duration
}

// FutureSnapshot 同时保留原始快照和按品种场次定位的合约及交易日。
// Age 是报价距 AsOf 的时长。Meta.Delay 单独记录该条从报价到可用的时长。
type FutureSnapshot struct {
	Tick    FutureTick
	Session Session
	AsOf    time.Time
	Age     time.Duration
}

// ErrStaleQuote 表示报价超过指定时效。旧报价附原始时刻返回，不能视为新成交。
var ErrStaleQuote = fmt.Errorf("stale future quote: %w", model.ErrNotCovered)

// FutureSnapshots 保存按具体合约分组的自有盘中报价，可并发读取。
type FutureSnapshots struct {
	source  string
	catalog *Catalog
	ticks   map[Key][]FutureTick
}

func snapshotKey(k Key) error {
	if err := k.Validate(); err != nil {
		return err
	}
	if k.Kind == Continuous {
		return ErrContinuous
	}
	if k.Kind != Listed || k.ID.Asset != model.AssetFuture || k.ID.Market != model.MarketCN || !supportedFuture(k.ID.Venue) {
		return model.ErrUnsupported
	}
	return nil
}

func (tick FutureTick) validate() error {
	if err := snapshotKey(tick.Key); err != nil {
		return err
	}
	if tick.At.String() == "" || tick.Available.String() == "" || tick.Available.Time().Before(tick.At.Time()) {
		return model.ErrInvalidTime
	}
	if strings.TrimSpace(tick.Reference) == "" || strings.TrimSpace(tick.PriceUnit) == "" ||
		tick.Last == nil && tick.Bid == nil && tick.Ask == nil ||
		tick.BidLots != nil && tick.Bid == nil || tick.AskLots != nil && tick.Ask == nil {
		return model.ErrInvalidRequest
	}
	for _, n := range []*model.Decimal{tick.BidLots, tick.AskLots, tick.VolumeLots, tick.OpenInterestLots} {
		if n != nil && (n.Sign() < 0 || !n.Rat().IsInt()) {
			return model.ErrInvalidValue
		}
	}
	if !tick.VolumeBasis.valid() || !tick.PositionBasis.valid() {
		return model.ErrInvalidRequest
	}
	if tick.VolumeLots != nil && tick.VolumeBasis == "" || tick.OpenInterestLots != nil && tick.PositionBasis == "" {
		return ErrCountingMissing
	}
	return nil
}

func (tick FutureTick) clone() FutureTick {
	for _, p := range []**model.Decimal{&tick.Last, &tick.Bid, &tick.Ask, &tick.BidLots, &tick.AskLots, &tick.VolumeLots, &tick.OpenInterestLots} {
		if *p != nil {
			v := **p
			*p = &v
		}
	}
	return tick
}

// NewFutureSnapshots 载入自有的一档快照。保留旧时刻的后续修订，不让迟到消息覆盖更新的成交时刻。
func NewFutureSnapshots(source string, catalog *Catalog, ticks []FutureTick) (*FutureSnapshots, error) {
	meta := model.Provenance{Source: source, Method: model.MethodCustom, Origin: model.OriginRaw,
		Coverage: model.Coverage{Market: model.MarketCN}, Precision: model.PrecisionUnknown}
	if catalog == nil || len(ticks) == 0 || meta.Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	if err := checkLocalSource(source); err != nil {
		return nil, err
	}
	b := &FutureSnapshots{source: source, catalog: catalog, ticks: make(map[Key][]FutureTick)}
	for _, tick := range ticks {
		if err := tick.validate(); err != nil {
			return nil, &ContractError{Key: tick.Key, Err: err}
		}
		b.ticks[tick.Key] = append(b.ticks[tick.Key], tick.clone())
	}
	for _, rows := range b.ticks {
		slices.SortFunc(rows, compareTick)
	}
	return b, nil
}

// 优先最新业务时刻。同一业务时刻再按版本实际可用时间倒序。
func compareTick(a, b FutureTick) int {
	return cmp.Or(b.At.Time().Compare(a.At.Time()), b.Available.Time().Compare(a.Available.Time()))
}

func (b *FutureSnapshots) latest(ctx context.Context, q SnapshotQuery) (FutureTick, error) {
	rows := b.ticks[q.Key]
	for i, tick := range rows {
		if err := ctx.Err(); err != nil {
			return FutureTick{}, err
		}
		if tick.Available.Time().After(q.AsOf) {
			continue
		}
		for _, other := range rows[i+1:] {
			if compareTick(tick, other) != 0 {
				break
			}
			if !reflect.DeepEqual(tick, other) {
				return FutureTick{}, model.ErrVersionConflict
			}
		}
		return tick.clone(), nil
	}
	return FutureTick{}, model.ErrNotCovered
}

// Snapshot 按报价原始时刻核对场次和历史规则。场外、停夜盘、失效合约均不回退到旧版报价。
func (b *FutureSnapshots) Snapshot(ctx context.Context, q SnapshotQuery) (model.Result[FutureSnapshot], error) {
	var out model.Result[FutureSnapshot]
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if _, err := q.describe(); err != nil {
		return out, err
	}
	out.Meta = model.Provenance{Source: b.source, Method: model.MethodCustom, Origin: model.OriginRaw,
		Coverage: model.Coverage{Market: q.Key.ID.Market}, Precision: model.PrecisionUnknown}
	tick, err := b.latest(ctx, q)
	if err != nil {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		fail(&out, "future.snapshot", &ContractError{Key: q.Key, Err: err})
		return finish(out)
	}
	hit, err := b.catalog.Session(ctx, SessionQuery{Key: q.Key, At: tick.At, AsOf: q.AsOf})
	if err != nil {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		fail(&out, "future.session", err)
		return finish(out)
	}
	date := hit.Time.TradingDay
	out.Meta.Coverage.Dates = &model.DateRange{Start: date, End: date}
	if err := hit.Rule.checkQuote(tick.PriceUnit, tick.PositionBasis); err != nil {
		fail(&out, "future.snapshot", &ContractError{Key: q.Key, Date: date, Err: err})
		return finish(out)
	}
	delay := tick.Available.Time().Sub(tick.At.Time())
	out.Meta.Delay, out.Meta.Precision = &delay, precision(tick.At)
	value := FutureSnapshot{Tick: tick, Session: hit, AsOf: q.AsOf, Age: q.AsOf.Sub(tick.At.Time())}
	out.Records = []model.Record[FutureSnapshot]{{Value: value}}
	if q.MaxAge > 0 && value.Age > q.MaxAge {
		fail(&out, "future.snapshot.age", &ContractError{Key: q.Key, Date: date, Err: ErrStaleQuote})
	}
	return finish(out)
}

func (q SnapshotQuery) describe() (guanchao.Scope, error) {
	if q.AsOf.IsZero() || q.MaxAge < 0 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return q.Key.market().scope("snapshot"), snapshotKey(q.Key)
}

var snapshotEndpoint = guanchao.NewEndpoint[SnapshotQuery, FutureSnapshot]("future.snapshot", SnapshotQuery.describe)

// FutureSnapshotEndpoint 返回具体期货合约的快照端点。
func FutureSnapshotEndpoint() *guanchao.Endpoint[SnapshotQuery, FutureSnapshot] {
	ep := *snapshotEndpoint
	return &ep
}

// RegisterSnapshots 只为已有快照的场所注册自有数据端点。
func (b *FutureSnapshots) RegisterSnapshots(client *guanchao.Client) error {
	return b.RegisterSnapshotsFor(client, guanchao.Local)
}

// RegisterSnapshotsFor 在获准的环境中登记自备具体期货合约快照，不订阅实时行情。
func (b *FutureSnapshots) RegisterSnapshotsFor(client *guanchao.Client, env guanchao.Environment) error {
	var scopes []guanchao.Scope
	seen := make(map[model.Venue]bool)
	for k := range b.ticks {
		if !seen[k.ID.Venue] {
			scopes = append(scopes, k.market().scope("snapshot"))
			seen[k.ID.Venue] = true
		}
	}
	return guanchao.RegisterFor(client, FutureSnapshotEndpoint(), b.source, model.MethodCustom, scopes,
		localReader[SnapshotQuery, FutureSnapshot](b.Snapshot), env)
}
