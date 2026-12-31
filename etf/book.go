package etf

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Book 保存用户自备的一个行情和份额资料集。构造后只读，查询不联网。
type Book struct {
	source     string
	directory  *fund.Directory
	prices     map[Kind]series[Quote]
	shares     series[Shares]
	references series[IOPV]
}

type series[T interface{ stamp() Stamp }] map[Listing]*stream[T]

// NotReceived 表示没有在截止时刻前收到该项资料。
const NotReceived Issue = "not_received"

type entry[T any] struct {
	value    T
	received *model.Instant
}

type stream[T any] struct {
	source     string
	latestOnly bool
	days       map[model.Date][]entry[T]
}

func (s series[T]) add(row T, acquired func(Stamp) (model.Instant, error)) error {
	st := row.stamp()
	h := s[st.Listing]
	if h == nil {
		h = &stream[T]{source: st.Source, latestOnly: st.LatestOnly, days: map[model.Date][]entry[T]{}}
		s[st.Listing] = h
	}
	rows := h.days[st.Day]
	if h.source != st.Source || h.latestOnly != st.LatestOnly || h.latestOnly && len(h.days) > 0 && len(rows) == 0 {
		return model.ErrVersionConflict
	}
	if h.latestOnly && len(rows) > 0 && st.At != nil && !rows[0].value.stamp().At.Time().Equal(st.At.Time()) {
		return model.ErrVersionConflict
	}
	item := entry[T]{value: row}
	if acquired != nil {
		at, err := acquired(st.clone())
		if err != nil {
			return err
		}
		if at.String() == "" {
			return model.ErrTimeUncertain
		}
		visible, err := st.Published.VisibleAt(at.Time())
		if !visible && !errors.Is(err, model.ErrTimeUncertain) {
			return model.ErrInvalidTime
		}
		item.received = &at
	}
	i := slices.IndexFunc(rows, func(old entry[T]) bool { return reflect.DeepEqual(old.value, row) })
	if i < 0 {
		h.days[st.Day] = append(rows, item)
	} else if item.received != nil && item.received.Time().Before(rows[i].received.Time()) {
		rows[i].received = item.received
	}
	return nil
}

// 同一时点按公开时间选整行修订。盘中只在可知的报价中按实际观察时刻取最新值，
// 晚到的旧报价不覆盖新报价。
func (s series[T]) get(l Listing, day model.Date, asOf time.Time) (T, *model.Instant, error) {
	var zero T
	h := s[l]
	if h == nil {
		return zero, nil, model.ErrNotCovered
	}
	rows := h.days[day]
	if len(rows) == 0 {
		if h.latestOnly {
			return zero, nil, OnlyLatest
		}
		return zero, nil, model.ErrNotCovered
	}
	var latest time.Time
	var indices []int
	var times []model.VersionTimes
	receivedLater := false
	for i, row := range rows {
		if row.received != nil && row.received.Time().After(asOf) {
			receivedLater = true
			continue
		}
		st := row.value.stamp()
		if st.At != nil {
			at := st.At.Time()
			if st.Published.At.Time().After(asOf) || at.Before(latest) {
				continue
			}
			if at.After(latest) {
				indices = indices[:0]
				times = times[:0]
				latest = at
			}
		}
		indices = append(indices, i)
		times = append(times, model.VersionTimes{Published: st.Published})
	}
	i, err := model.LatestKnown(times, asOf)
	if err != nil {
		return zero, nil, err
	}
	if i < 0 {
		if receivedLater {
			return zero, nil, NotReceived
		}
		return zero, nil, Unpublished
	}
	row := rows[indices[i]]
	return row.value, copyOf(row.received), nil
}

// New 接收沪深 ETF 资料。每个标的的日线、盘中快照、IOPV、份额四组序列分别独立，
// 每组使用一个来源。只有最新值时不得在同组中混入其他日期。
func New(source string, directory *fund.Directory, data Data) (*Book, error) {
	return newBook(source, directory, data, nil)
}

// NewCaptured 在公开时间之外，逐条绑定本人实际接收时间。acquired 在构造时读取
// 该来源、份额、观察时刻和版本的取件记录，不得以采集时刻改写版本公开时间。
// 查询排除截至当时尚未取得的资料，仍按公开时间选择更正，不按到达顺序覆盖。
func NewCaptured(source string, directory *fund.Directory, data Data, acquired func(Stamp) (model.Instant, error)) (*Book, error) {
	if acquired == nil {
		return nil, model.ErrInvalidRequest
	}
	return newBook(source, directory, data, acquired)
}

func newBook(source string, directory *fund.Directory, data Data, acquired func(Stamp) (model.Instant, error)) (*Book, error) {
	b := &Book{source: source, directory: directory, prices: map[Kind]series[Quote]{Daily: {}, Snapshot: {}}, shares: series[Shares]{}, references: series[IOPV]{}}
	if directory == nil || len(data.Quotes)+len(data.Shares)+len(data.References) == 0 || b.meta(nil).Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	bad := func(section string, i int, cause error) error {
		return model.NewError(model.ErrData, fmt.Errorf("etf %s row %d: %w", section, i+1, cause))
	}
	for i, row := range data.Quotes {
		q, err := normalize(row)
		if err != nil {
			return nil, bad("quote", i, err)
		}
		if err := b.prices[q.Kind].add(q, acquired); err != nil {
			return nil, bad("quote", i, err)
		}
	}
	for i, row := range data.Shares {
		if !row.Stamp.valid(false) || strings.TrimSpace(row.Frequency) == "" {
			return nil, bad("shares", i, model.ErrInvalidValue)
		}
		if row.Quantity.Unit != model.UnitFundShare && row.Quantity.Unit != model.UnitTenThousandFundShares {
			return nil, bad("shares", i, model.ErrUnitMismatch)
		}
		v, err := convert(row.Quantity, model.UnitFundShare, nil)
		if err != nil {
			return nil, bad("shares", i, err)
		}
		if err := b.shares.add(Shares{Stamp: row.Stamp.clone(), Quantity: v, Frequency: row.Frequency}, acquired); err != nil {
			return nil, bad("shares", i, err)
		}
	}
	for i, row := range data.References {
		if !row.Stamp.valid(true) {
			return nil, bad("iopv", i, model.ErrInvalidTime)
		}
		v, err := convert(row.Value, model.UnitCurrency, nil)
		if err != nil {
			return nil, bad("iopv", i, err)
		}
		if err := b.references.add(IOPV{Stamp: row.Stamp.clone(), Value: v}, acquired); err != nil {
			return nil, bad("iopv", i, err)
		}
	}
	return b, nil
}

func (b *Book) meta(dates *model.DateRange) model.Provenance {
	return model.Provenance{Source: b.source, Origin: model.OriginRaw, Method: model.MethodCustom, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: model.MarketCN, Dates: dates}}
}

// ResolveListing 按业务日和当时可知的目录，从沪深场内工具反查唯一产品、份额键，
// 再核对正向映射及存续期。未知类别、目录缺口、多解和错场所都不产生绑定。
func ResolveListing(ctx context.Context, d *fund.Directory, id model.InstrumentID, day model.Date, asOf time.Time) (Listing, error) {
	if d == nil || id.Validate() != nil {
		return Listing{}, model.ErrInvalidRequest
	}
	if id.Market != model.MarketCN || id.Asset != model.AssetETF || id.Venue != model.VenueXSHG && id.Venue != model.VenueXSHE {
		return Listing{}, model.ErrUnsupported
	}
	listing, _, err := resolve(ctx, d, id, day, asOf)
	return listing, err
}

func resolve(ctx context.Context, d *fund.Directory, id model.InstrumentID, day model.Date, at time.Time) (Listing, model.Currency, error) {
	other, err := d.Resolve(ctx, fund.Query{Market: id.Market, Venue: id.Venue, TradingCode: id.Code, Day: day, AsOf: at})
	if err != nil {
		return Listing{}, "", errors.Join(WrongListing, err)
	}
	key, err := other.Key()
	if err != nil {
		return Listing{}, "", errors.Join(WrongListing, err)
	}
	c, err := d.Resolve(ctx, fund.Query{Market: key.Market, Product: key.Product, Share: key.Share, Day: day, AsOf: at})
	if err != nil {
		return Listing{}, "", errors.Join(WrongListing, err)
	}
	actual, err := c.Instrument(id.Venue)
	if err != nil || actual != id {
		return Listing{}, "", errors.Join(WrongListing, err)
	}
	for _, life := range []fund.Lifecycle{c.Product.Life, c.Share.Life} {
		if life.Established > day || life.Terminated != "" && day > life.Terminated {
			return Listing{}, "", WrongListing
		}
	}
	return Listing{Key: key, Instrument: id}, c.Share.Currency, nil
}

func (b *Book) currency(ctx context.Context, l Listing, day model.Date, at time.Time) (model.Currency, error) {
	listing, currency, err := resolve(ctx, b.directory, l.Instrument, day, at)
	if err != nil {
		return "", err
	}
	if listing != l {
		return "", WrongListing
	}
	return currency, nil
}
