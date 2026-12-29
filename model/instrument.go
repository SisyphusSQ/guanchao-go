// Package model 定义调用方、数据源和 SDK 共用的金融数据类型。
package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Market 表示证券所属市场。
type Market string

// MarketCN 表示中国内地市场。
const MarketCN Market = "CN"

// Venue 表示市场中的交易场所。
type Venue string

const (
	// VenueCIBM 是 SDK 对中国银行间债券市场使用的场所标签。
	VenueCIBM Venue = "CIBM"
	// VenueXSHG 表示上海证券交易所。
	VenueXSHG Venue = "XSHG"
	// VenueXSHE 表示深圳证券交易所。
	VenueXSHE Venue = "XSHE"
	// VenueBJSE 表示北京证券交易所。
	VenueBJSE Venue = "BJSE"
	// VenueSHFE 表示上海期货交易所。
	VenueSHFE Venue = "SHFE"
	// VenueINE 表示上海国际能源交易中心。
	VenueINE Venue = "INE"
	// VenueCZCE 表示郑州商品交易所。
	VenueCZCE Venue = "CZCE"
	// VenueDCE 表示大连商品交易所。
	VenueDCE Venue = "DCE"
	// VenueCFFEX 表示中国金融期货交易所。
	VenueCFFEX Venue = "CFFEX"
	// VenueGFEX 表示广州期货交易所。
	VenueGFEX Venue = "GFEX"
	// VenueSGE 表示上海黄金交易所。
	VenueSGE Venue = "SGE"
)

// AssetClass 表示资产类别。
type AssetClass string

const (
	// AssetStock 表示股票。
	AssetStock AssetClass = "stock"
	// AssetIndex 表示指数。
	AssetIndex AssetClass = "index"
	// AssetFund 表示基金目录及非 ETF 基金交易工具。
	AssetFund AssetClass = "fund"
	// AssetETF 表示已核实交易场所的 ETF 交易工具。
	AssetETF AssetClass = "etf"
	// AssetBond 表示债券，包括可转换公司债券。
	AssetBond AssetClass = "bond"
	// AssetFuture 表示期货。
	AssetFuture AssetClass = "future"
	// AssetOption 表示期权。
	AssetOption AssetClass = "option"
	// AssetMetal 表示贵金属现货和延期品种。
	AssetMetal AssetClass = "metal"
)

// InstrumentID 是可比较的证券标识。四个字段共同构成键，名称和供应商别名不参与比较。
// 零值无效。需要表达可选证券的字段可使用 *InstrumentID。
type InstrumentID struct {
	Market Market
	Venue  Venue
	Asset  AssetClass
	Code   string // 场所内的本地代码，区分大小写，保留前导零。
}

var (
	// ErrInvalidInstrumentID 表示证券标识无效，调用方可用 errors.Is 判断。
	ErrInvalidInstrumentID = errors.New("invalid instrument ID")
	// ErrUnqualifiedCode 表示只提供了本地代码。调用方可以用 ResolveCode 在明确的候选范围内查找。
	ErrUnqualifiedCode = fmt.Errorf("%w: bare code requires market, venue and asset", ErrInvalidInstrumentID)
	// ErrAmbiguousCode 表示候选范围内有多个不同的证券标识与本地代码匹配。
	ErrAmbiguousCode = errors.New("ambiguous instrument code")
	// ErrCodeNotFound 表示本地代码在调用方提供的候选范围内没有匹配项。
	ErrCodeNotFound = errors.New("instrument code not found in candidates")
)

// 只约束 SDK 的分类标签。本地代码由各市场定义，不套用统一的格式或长度。
var (
	upperLabel = regexp.MustCompile(`^[A-Z][A-Z0-9_-]*$`)
	assetLabel = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
)

// ValidateMarketVenue 检查市场和场所标签及已知的归属关系。仅在业务需要场所时调用。
func ValidateMarketVenue(market Market, venue Venue) error {
	switch {
	case !upperLabel.MatchString(string(market)):
		return fmt.Errorf("%w: invalid market", ErrInvalidInstrumentID)
	case !upperLabel.MatchString(string(venue)):
		return fmt.Errorf("%w: invalid venue", ErrInvalidInstrumentID)
	}
	switch venue {
	case VenueCIBM, VenueXSHG, VenueXSHE, VenueBJSE, VenueSHFE, VenueINE, VenueCZCE, VenueDCE, VenueCFFEX, VenueGFEX, VenueSGE:
		if market != MarketCN {
			return fmt.Errorf("%w: venue requires CN market", ErrInvalidInstrumentID)
		}
	}
	return nil
}

// Validate 检查资产标签格式，允许已知类别以外的业务扩展。
func (a AssetClass) Validate() error {
	if !assetLabel.MatchString(string(a)) {
		return fmt.Errorf("%w: invalid asset class", ErrInvalidInstrumentID)
	}
	return nil
}

// Validate 检查标签大小写、已知场所与市场的归属关系及代码完整性。
// 允许使用新的市场、场所和资产类别，不查询证券名录或推断交易场所。
func (id InstrumentID) Validate() error {
	if err := ValidateMarketVenue(id.Market, id.Venue); err != nil {
		return err
	}
	if err := id.Asset.Validate(); err != nil {
		return err
	}
	if !validLocalCode(id.Code) {
		return fmt.Errorf("%w: invalid local code", ErrInvalidInstrumentID)
	}
	return nil
}

func validLocalCode(code string) bool {
	// JSON 解码会把损坏的 UTF-8 或孤立的 UTF-16 代理项转为替代字符。
	// 拒绝该标记，防止不同的损坏代码合并成同一个键。
	return code != "" && strings.TrimSpace(code) == code && strings.IndexFunc(code, func(r rune) bool {
		return r == utf8.RuneError || unicode.IsControl(r)
	}) < 0
}

// ParseInstrumentID 解析“市场:场所:资产类别:本地代码”。只将前三个冒号作为分隔符。
// 不含分隔符的裸码返回 ErrUnqualifiedCode，不根据代码前缀猜测场所。
func ParseInstrumentID(text string) (InstrumentID, error) {
	parts := strings.SplitN(text, ":", 4)
	if len(parts) == 1 && validLocalCode(text) {
		return InstrumentID{}, ErrUnqualifiedCode
	}
	if len(parts) != 4 {
		return InstrumentID{}, ErrInvalidInstrumentID
	}
	id := InstrumentID{Market: Market(parts[0]), Venue: Venue(parts[1]), Asset: AssetClass(parts[2]), Code: parts[3]}
	if err := id.Validate(); err != nil {
		return InstrumentID{}, err
	}
	return id, nil
}

// MarshalText 编码规范标识，供文本、JSON 字符串和 JSON 对象键使用。
func (id InstrumentID) MarshalText() ([]byte, error) {
	if err := id.Validate(); err != nil {
		return nil, err
	}
	return []byte(string(id.Market) + ":" + string(id.Venue) + ":" + string(id.Asset) + ":" + id.Code), nil
}

// UnmarshalText 解码规范标识，失败时保留原值。
func (id *InstrumentID) UnmarshalText(text []byte) error {
	parsed, err := ParseInstrumentID(string(text))
	if err != nil {
		return err
	}
	*id = parsed
	return nil
}

// UnmarshalJSON 要求非空的标识字符串，避免 JSON null 静默沿用上一次的证券。
func (id *InstrumentID) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return fmt.Errorf("%w: expected a JSON string", ErrInvalidInstrumentID)
	}
	return id.UnmarshalText([]byte(text))
}

// ResolveCode 仅在给定的候选范围内按原始大小写匹配本地代码。
// 相同标识的重复记录只计一次。多个不同标识匹配时返回 ErrAmbiguousCode。
func ResolveCode(code string, candidates []InstrumentID) (InstrumentID, error) {
	if !validLocalCode(code) {
		return InstrumentID{}, ErrInvalidInstrumentID
	}
	var match InstrumentID
	for _, id := range candidates {
		if id.Code != code {
			continue
		}
		if err := id.Validate(); err != nil {
			return InstrumentID{}, err
		}
		if match.Code != "" && match != id {
			return InstrumentID{}, ErrAmbiguousCode
		}
		match = id
	}
	if match.Code == "" {
		return InstrumentID{}, ErrCodeNotFound
	}
	return match, nil
}
