// Package fx 查询自有的人民币中间价和外汇报价，所有币种方向、数量及换算均显式指定。
package fx

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"golang.org/x/text/currency"
)

// Kind 区分人民币中间价和报价方不同业务的买卖价。
type Kind string

const (
	CNYFixing  Kind = "cny_fixing"
	Spot       Kind = "spot"
	Transfer   Kind = "bank_transfer"
	Cash       Kind = "bank_cash"
	Indicative Kind = "indicative"
)

var (
	ErrPair        = errors.New("invalid or unrelated currency pair")
	ErrQuantity    = errors.New("invalid base quantity")
	ErrPrice       = errors.New("invalid quote price or side")
	ErrDate        = errors.New("no matching quote on this market date and value date")
	ErrHistory     = errors.New("missing earlier quote version")
	ErrUnpublished = errors.New("no publication visible by cutoff")
	ErrNoBid       = errors.New("source bid unavailable")
	ErrNoAsk       = errors.New("source ask unavailable")
)

// Pair 表示以 Counter 的金额报价一定数量的 Base。
type Pair struct {
	Base    model.Currency
	Counter model.Currency
}

func (p Pair) validate() error {
	for _, c := range []model.Currency{p.Base, p.Counter} {
		u, err := currency.ParseISO(string(c))
		if err != nil || u == currency.XXX || u == currency.XTS || u.String() != string(c) {
			return model.ErrInvalidCurrency
		}
	}
	if p.Base == p.Counter {
		return ErrPair
	}
	return nil
}

// Key 确定来源内一条报价序列的一天。ValueDate 未披露时留空，只能与未披露的记录匹配。
// Channel 区分报价行或市场渠道，Date 为发布地业务日，Zone 为其 IANA 时区。
type Key struct {
	Market    model.Market
	Channel   string
	Kind      Kind
	Pair      Pair
	Date      model.Date
	Zone      string
	ValueDate model.Date `json:",omitempty"`
}

// Prices 的 Rate 用于人民币中间价及单独的参考价换算。Bid、Ask 是报价方买入、卖出基准币的价格。
type Prices struct {
	Rate *model.Decimal `json:",omitempty"`
	Bid  *model.Decimal `json:",omitempty"`
	Ask  *model.Decimal `json:",omitempty"`
}

// Quote 是原始报价。Observed 为市场观测时刻，Published 为首次公开时间。
// 同一条行情修订时沿用 Observed，各版分别提供 Version、Reference 和修订公布时间 Revised。
// Effective 为另行说明的生效日，与结算使用的 ValueDate 独立。
type Quote struct {
	Key       Key
	Quantity  model.Decimal
	Prices    Prices
	Observed  *model.Instant `json:",omitempty"`
	Published model.Publication
	Revised   *model.Publication `json:",omitempty"`
	Effective model.Date         `json:",omitempty"`
	Version   string
	Reference string
}

// Book 是按业务键和实际可知时间查询的只读索引。
type Book struct {
	source string
	rows   map[Key][]Quote
}

func provenance(source string, market model.Market, dates *model.DateRange) model.Provenance {
	return model.Provenance{Source: source, Method: model.MethodFile, Origin: model.OriginRaw,
		Coverage: model.Coverage{Market: market, Dates: dates}, Precision: model.PrecisionDate}
}

func (k Key) validate() error {
	if err := k.Pair.validate(); err != nil {
		return err
	}
	if k.Date.Validate() != nil || k.ValueDate != "" && k.ValueDate.Validate() != nil {
		return ErrDate
	}
	if _, err := (model.Publication{Day: k.Date, Zone: k.Zone}).DatesIn(k.Zone); err != nil {
		return err
	}
	if provenance(k.Channel, k.Market, nil).Validate() != nil {
		return model.ErrInvalidRequest
	}
	switch k.Kind {
	case CNYFixing:
		if k.Market != model.MarketCN || k.Zone != "Asia/Shanghai" || k.Pair.Base != model.CurrencyCNY && k.Pair.Counter != model.CurrencyCNY {
			return ErrPair
		}
	case Spot, Transfer, Cash, Indicative:
	default:
		return model.ErrInvalidRequest
	}
	return nil
}

func (q Quote) times() model.VersionTimes {
	return model.VersionTimes{Published: q.Published, Revised: q.Revised, Effective: q.Effective}
}

func (q Quote) validate() error {
	if err := q.Key.validate(); err != nil {
		return err
	}
	if strings.TrimSpace(q.Version) == "" || strings.TrimSpace(q.Reference) == "" {
		return model.ErrData
	}
	if q.Quantity.Sign() <= 0 {
		return ErrQuantity
	}
	p := q.Prices
	if q.Key.Kind == CNYFixing {
		if p.Rate == nil || p.Bid != nil || p.Ask != nil {
			return ErrPrice
		}
	} else if p.Rate != nil || (p.Bid == nil && p.Ask == nil) || (p.Bid != nil && p.Ask != nil && p.Bid.Cmp(*p.Ask) > 0) {
		return ErrPrice
	}
	for _, v := range []*model.Decimal{p.Rate, p.Bid, p.Ask} {
		if v != nil && v.Sign() <= 0 {
			return ErrPrice
		}
	}
	if q.Effective != "" && q.Effective.Validate() != nil {
		return ErrDate
	}
	if q.Observed != nil {
		d, err := model.DateAt(q.Observed.Time(), q.Key.Zone)
		if q.Observed.String() == "" || err != nil || d != q.Key.Date {
			return ErrDate
		}
	} else if q.Key.Kind == Spot {
		return model.ErrInvalidTime
	}
	// 日期级首发可能跨市场的两个自然日，须分别核实更正是否早于报价日或观测。
	for _, release := range []*model.Publication{&q.Published, q.Revised} {
		if release == nil {
			continue
		}
		window, err := release.DatesIn(q.Key.Zone)
		if err != nil {
			return err
		}
		if window.End < q.Key.Date {
			return ErrDate
		}
		if q.Observed != nil {
			known, _ := release.VisibleAt(q.Observed.Time())
			if known && (release.At == nil || release.At.Time().Before(q.Observed.Time())) {
				return model.ErrInvalidTime
			}
		}
	}
	if q.Revised != nil {
		if _, err := model.LatestPublished([]model.VersionTimes{q.times()}); err != nil {
			return err
		}
	}
	return nil
}

func copyPtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	x := *p
	return &x
}

func (q Quote) clone() Quote {
	q.Published.At = copyPtr(q.Published.At)
	q.Observed = copyPtr(q.Observed)
	if q.Revised != nil {
		q.Revised = copyPtr(q.Revised)
		q.Revised.At = copyPtr(q.Revised.At)
	}
	q.Prices = Prices{Rate: copyPtr(q.Prices.Rate), Bid: copyPtr(q.Prices.Bid), Ask: copyPtr(q.Prices.Ask)}
	return q
}

// Read 读取自有 JSON 数组，一行语义错误也不发布截断的历史。仅接受调用方自定义来源。
func Read(source string, input io.Reader) (*Book, error) {
	if input == nil || provenance(source, model.MarketCN, nil).Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	if builtin.Reserved(source) {
		return nil, model.ErrUnsupported
	}
	raw, err := io.ReadAll(input)
	if err != nil {
		return nil, model.NewError(model.ErrParse, err)
	}
	var quotes []Quote
	if err := strictjson.Decode(raw, &quotes); err != nil {
		return nil, model.NewError(model.ErrParse, err)
	}
	if len(quotes) == 0 {
		return nil, model.ErrData
	}
	b := &Book{source: source, rows: make(map[Key][]Quote)}
	for i, q := range quotes {
		if err := q.validate(); err != nil {
			return nil, fmt.Errorf("quote %d: %w", i, model.NewError(model.ErrData, err))
		}
		same := b.rows[q.Key]
		if len(same) > 0 && (same[0].Observed == nil) != (q.Observed == nil) {
			return nil, fmt.Errorf("quote %d: %w", i, model.NewError(model.ErrData, model.ErrTimeUncertain))
		}
		b.rows[q.Key] = append(same, q)
	}
	return b, nil
}
