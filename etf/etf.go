// Package etf 对齐获权的沪深 ETF 场内原价、基金份额披露和折溢价基准。
package etf

import (
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// Listing 同时限定基金份额和场内交易工具，不能仅用一个裸码跨产品或场所关联。
type Listing struct {
	Key        fund.ShareKey
	Instrument model.InstrumentID
}

func (l Listing) valid() bool {
	id := l.Instrument
	return l.Key.Validate() == nil && id.Validate() == nil && id.Market == l.Key.Market && id.Market == model.MarketCN &&
		id.Asset == model.AssetETF && (id.Venue == model.VenueXSHG || id.Venue == model.VenueXSHE)
}

// Stamp 保存实际业务日和该版资料的公开时间。At 是盘中报价或参考值的观察时刻。
// Source 是实际出处的公开标识，不能填凭据或 URL。LatestOnly 表示来源仅提供最新截面。
type Stamp struct {
	Listing
	Day             model.Date
	At              *model.Instant
	Published       model.Publication
	Source, Version string
	LatestOnly      bool
}

func (s Stamp) stamp() Stamp { return s }

func copyOf[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func (s Stamp) clone() Stamp {
	s.At = copyOf(s.At)
	s.Published.At = copyOf(s.Published.At)
	return s
}

// Kind 区分按交易日记录的日线和带实际报价时刻的盘中快照。
type Kind string

const (
	Daily    Kind = "day"
	Snapshot Kind = "snapshot"
)

// QuoteRow 的 Price 为日线收盘或盘中成交价，按每份基金报价。日线 Status 必填。
// 若来源只有收盘价，可留空其他列，查询会报告日线不完整。Lot 只适用于以手报告的成交量。
type QuoteRow[T any] struct {
	Stamp
	Kind            Kind
	Basis           stock.PriceBasis
	Status          stock.BarStatus
	Price           T
	Open, High, Low *T
	Volume, Amount  *T
	Lot             *model.QuantitySpec
}

// QuoteInput 是来源原始字段。
type QuoteInput = QuoteRow[model.Value]

// Quote 保留原始列及其精确换算。
type Quote = QuoteRow[model.Conversion]

// ShareRow 是披露的份额数量。Frequency 按资料填写，例如季度末或每日，未知填 unknown。
type ShareRow[T any] struct {
	Stamp
	Quantity  T
	Frequency string
}

// ShareInput 只接收份或万份。
type ShareInput = ShareRow[model.Value]

// Shares 的 Quantity.Normalized 以份为单位。
type Shares = ShareRow[model.Conversion]

// ReferenceRow 是逐时点披露的每份参考净值，不接受用昨日净值构造的替代值。
type ReferenceRow[T any] struct {
	Stamp
	Value T
}

// ReferenceInput 表达来源原始 IOPV。
type ReferenceInput = ReferenceRow[model.Value]

// IOPV 保留来源值和归一到主币单位的每份参考净值。
type IOPV = ReferenceRow[model.Conversion]

// Data 由调用方按来源和业务日期整理，三类资料的来源、公开时间和覆盖可以不同。
type Data struct {
	Quotes     []QuoteInput
	Shares     []ShareInput
	References []ReferenceInput
}

// Query 指定应有的确切日期，Days 必须严格递增，不做前向或后向填充。
type Query struct {
	Listing
	Days []model.Date
	AsOf time.Time
}

// QuoteQuery 明确查询收盘日线或指定业务日截至 AsOf 的最新可知报价。
type QuoteQuery struct {
	Query
	Kind Kind
}

// Issue 表示无法提供数据或不能计算折溢价的具体原因，可用 errors.Is 匹配。
type Issue string

const (
	MissingShares     Issue = "missing_shares"
	OnlyLatest        Issue = "latest_only"
	Unpublished       Issue = "not_published"
	WrongListing      Issue = "listing"
	PartialBar        Issue = "partial_daily"
	Unfinished        Issue = "unfinished"
	InvalidPrice      Issue = "invalid_price"
	InvalidReference  Issue = "invalid_reference"
	Stale             Issue = "stale"
	DifferentDay      Issue = "different_day"
	DifferentCurrency Issue = "different_currency"
)

func (i Issue) Error() string { return "etf: " + string(i) }
