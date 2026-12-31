// Package fund 按产品、份额和交易渠道查询调用方自备的公募基金资料。
package fund

import (
	"slices"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ProductID 在同一目录、市场内标识一个产品，不能因代码复用而重复分配。
type ProductID string

// ShareID 在一个产品内标识一项份额，不从类别字母或交易代码推断。
type ShareID string

// ShareKey 是跨业务使用的稳定份额键。跨目录前须先核实两边采用相同的身份体系。
type ShareKey struct {
	Market  model.Market
	Product ProductID
	Share   ShareID
}

// Validate 检查份额键完整性，实际存在性和有效期由目录核对。
func (k ShareKey) Validate() error {
	if (model.Coverage{Market: k.Market}).Validate() != nil || strings.TrimSpace(string(k.Product)) == "" || strings.TrimSpace(string(k.Share)) == "" {
		return model.ErrInvalidRequest
	}
	return nil
}

// Category 是可并存的产品标签，允许保留其他来源分类。
type Category string

const (
	Index       Category = "index"
	MoneyMarket Category = "money_market"
	ETF         Category = "etf"
	LOF         Category = "lof"
	QDII        Category = "qdii"
	FOF         Category = "fof"
	Feeder      Category = "feeder" // 联接基金，与目标 ETF 分开。
)

// Channel 区分场内交易和场外业务。未核实渠道时省略对应记录。
type Channel string

const (
	Exchange    Channel = "exchange"
	OffExchange Channel = "off_exchange"
)

// Route 给出渠道独立的标识，不将场外代码当成交易所代码。
type Route struct {
	Channel Channel
	Venue   model.Venue // 仅场内填写。
	Code    string
}

// Alias 是来源限定的名称或标识。多个产品或份额可以采用相同别名。
type Alias struct {
	Source string
	Value  string
}

// ChangeKind 标明本版资料中已生效的变动。
type ChangeKind string

const (
	Transformed  ChangeKind = "transformed"
	Merged       ChangeKind = "merged"
	ShareChanged ChangeKind = "share_changed"
	Liquidated   ChangeKind = "liquidated"
)

// Predecessor 只记录有明确依据的前身，产品层级关系留空 Share。
type Predecessor struct {
	Product ProductID
	Share   ShareID
}

// Change 表示本期状态的由来。合并可列出多个前身，不据此把历史数据合并。
type Change struct {
	Kind      ChangeKind
	Day       model.Date
	From      []Predecessor
	Reference string `json:",omitempty"`
}

// Lifecycle 按资料原有粒度记录发行、成立、终止与变动。未知日期留空。
type Lifecycle struct {
	Issued      model.Date `json:",omitempty"`
	Established model.Date `json:",omitempty"`
	Terminated  model.Date `json:",omitempty"`
	Change      *Change    `json:",omitempty"`
}

func (l Lifecycle) clone() Lifecycle {
	if l.Change != nil {
		change := *l.Change
		change.From = slices.Clone(change.From)
		l.Change = &change
	}
	return l
}

// Product 是一个有效区间内的基金产品。Dates 零值继承快照。
type Product struct {
	ID         ProductID
	Code       string
	Name       string
	Manager    string
	Categories []Category
	Aliases    []Alias
	Dates      model.DateRange
	Life       Lifecycle
}

func (p Product) clone() Product {
	p.Categories = slices.Clone(p.Categories)
	p.Aliases = slices.Clone(p.Aliases)
	p.Life = p.Life.clone()
	return p
}

// SingleClass 仅用于已确认不分级的份额。未知类别应留空。
const SingleClass = "single"

// Share 是产品下的一项份额。同一份额可以包含多个渠道，Dates 零值继承产品。
type Share struct {
	ID       ShareID
	Code     string
	Name     string
	Class    string
	Currency model.Currency
	Routes   []Route
	Aliases  []Alias
	Dates    model.DateRange
	Life     Lifecycle
}

func (s Share) clone() Share {
	s.Routes = slices.Clone(s.Routes)
	s.Aliases = slices.Clone(s.Aliases)
	s.Life = s.Life.clone()
	return s
}

// Candidate 是指定日期的匹配项。产品已有资料但没有可确认份额时 Share 为空。
type Candidate struct {
	Market    model.Market
	Product   Product
	Share     *Share `json:",omitempty"`
	Published model.Publication
}

// Key 取得候选项的稳定键，不判断它是不是整份查询中唯一的候选。
func (c Candidate) Key() (ShareKey, error) {
	if c.Share == nil || c.Share.Class == "" {
		return ShareKey{}, model.ErrNotCovered
	}
	k := ShareKey{Market: c.Market, Product: c.Product.ID, Share: c.Share.ID}
	return k, k.Validate()
}

// Instrument 从已确认的场内交易渠道取得唯一交易工具。场所可省略，多解时拒绝选取。
func (c Candidate) Instrument(venue model.Venue) (model.InstrumentID, error) {
	if _, err := c.Key(); err != nil {
		return model.InstrumentID{}, err
	}
	if venue != "" && model.ValidateMarketVenue(c.Market, venue) != nil {
		return model.InstrumentID{}, model.ErrInvalidRequest
	}
	if len(c.Product.Categories) == 0 {
		return model.InstrumentID{}, model.ErrNotCovered
	}
	asset := model.AssetFund
	if slices.Contains(c.Product.Categories, ETF) {
		asset = model.AssetETF
	}
	var found model.InstrumentID
	for _, r := range c.Share.Routes {
		if r.Channel != Exchange || venue != "" && r.Venue != venue {
			continue
		}
		id := model.InstrumentID{Market: c.Market, Venue: r.Venue, Asset: asset, Code: r.Code}
		if err := id.Validate(); err != nil {
			return model.InstrumentID{}, err
		}
		if found.Code != "" && found != id {
			return model.InstrumentID{}, model.ErrAmbiguousCode
		}
		found = id
	}
	if found.Code == "" {
		return model.InstrumentID{}, model.ErrNotCovered
	}
	return found, nil
}
