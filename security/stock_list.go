package security

import (
	"errors"
	"net/http"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// StockListConfig 是在线股票目录的传输配置。来源固定主机、限额及禁止重试要求。
// 调用方注入可信的匿名单跳传输，在全部查询退出后负责释放资源。
type StockListConfig struct {
	Transport http.RoundTripper `json:"-"`
	Policy    guanchao.HTTPPolicy
	Diagnose  func(guanchao.HTTPDiagnostic) `json:"-"`
}

// String 避免记录传输和回调的具体配置。
func (StockListConfig) String() string { return "security.StockListConfig" }

// GoString 防止调试输出展开配置。
func (c StockListConfig) GoString() string { return c.String() }

// StockListRequest 查询来源此刻提供的沪深北股票目录，含其保留的历史证券。
// Expected 可选，若指定则须独立确认同一来源、同一版本和范围内三个场所的预期总数。
// 不以本次返回的行数或不同口径的其他来源替代独立证据。
type StockListRequest struct {
	Expected map[model.Venue]int
}

// ErrUnverifiedStockCount 表示已得到目录记录，但来源未提供总数且没有独立预期。
// 仍可在部分结果中按完整身份查找详情。
var ErrUnverifiedStockCount = errors.New("stock directory count unconfirmed")

// StockProfile 是当前来源对该代码的描述，不能充当跨期稳定身份或历史时点名录。
// 未提供币种、上市状态或日期时对应字段为空。上市状态不能判断盘中能否交易。
type StockProfile struct {
	ID         model.InstrumentID
	Symbol     string // 来源原码，保留交易所后缀。
	Name       string
	Area       string         `json:",omitempty"`
	Industry   string         `json:",omitempty"`
	FullName   string         `json:",omitempty"`
	Board      string         `json:",omitempty"`
	Currency   model.Currency `json:",omitempty"`
	Listing    Listing        `json:",omitempty"`
	ListedOn   model.Date     `json:",omitempty"`
	DelistedOn model.Date     `json:",omitempty"` // 来源报告的日期，可能尚未到达。
	ObservedOn model.Date     `json:",omitempty"` // 来源逐行观察日，不是发布时间。
	Zone       string
	Version    string // 对应的来源字段口径，不代表来源为各行提供了同一时点的快照。
}

var stockList = guanchao.NewEndpoint[StockListRequest, StockProfile]("security.stock_list", func(q StockListRequest) (guanchao.Scope, error) {
	if n := len(q.Expected); n != 0 && (n != 3 ||
		q.Expected[model.VenueXSHG] < 1 || q.Expected[model.VenueXSHE] < 1 || q.Expected[model.VenueBJSE] < 1) {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return guanchao.Scope{Market: model.MarketCN, Asset: model.AssetStock, Granularity: "snapshot"}, nil
})

// StockListEndpoint 返回沪深北股票目录端点。三场所合为一次请求范围。
func StockListEndpoint() *guanchao.Endpoint[StockListRequest, StockProfile] {
	ep := *stockList
	return &ep
}

func stockIdentity(id model.InstrumentID) (guanchao.Scope, error) {
	if id.Market != model.MarketCN || id.Asset != model.AssetStock ||
		(id.Venue != model.VenueXSHG && id.Venue != model.VenueXSHE && id.Venue != model.VenueBJSE) ||
		len(id.Code) != 6 || strings.Trim(id.Code, "0123456789") != "" {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: "snapshot"}, nil
}

var stockDetail = guanchao.NewEndpoint[model.InstrumentID, StockProfile]("security.stock_detail", stockIdentity)

// StockDetailEndpoint 查询已提供独立单券接口的来源。仅接受场所和类型完整的股票身份。
func StockDetailEndpoint() *guanchao.Endpoint[model.InstrumentID, StockProfile] {
	ep := *stockDetail
	return &ep
}

// FindStock 按完整证券身份在已取得的目录中查找唯一详情，不发请求。
// 部分结果中命中一条有效记录时返回该条及其出处，目录的总体缺口仍见原结果。
// 未命中只表示本份目录未覆盖，不能据此推断股票不存在或已经退市。
func FindStock(list model.Result[StockProfile], id model.InstrumentID) (model.Record[StockProfile], error) {
	var out model.Record[StockProfile]
	if _, err := stockIdentity(id); err != nil {
		return out, err
	}
	if err := list.Validate(); err != nil {
		return out, err
	}
	for _, row := range list.Records {
		if row.Value.ID != id {
			continue
		}
		if out.Meta != nil {
			return model.Record[StockProfile]{}, model.ErrAmbiguousCode
		}
		out = row
		if out.Meta == nil {
			out.Meta = &list.Meta
		}
	}
	if out.Meta == nil {
		return out, errors.Join(model.ErrNotCovered, list.Err())
	}
	return out, nil
}
