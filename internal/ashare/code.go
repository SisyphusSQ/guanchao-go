// Package ashare 仅核对沪深 A 股候选代码段，不判断实际上市期、证券身份或来源权限。
package ashare

import (
	"regexp"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var six = regexp.MustCompile(`^[0-9]{6}$`)

// InShanghaiMainBoard 限沪市主板 A 股候选代码段，排除科创板、指数与基金。
func InShanghaiMainBoard(id model.InstrumentID) bool {
	return id.Venue == model.VenueXSHG && InSHSZRange(id) && id.Code[:2] == "60"
}

// InSHSZRange 检查明确指定的场所与代码是否落在已核对的子集内。
// 代码段资料见 docs/tdx.md。是否可请求具体品种仍须各来源独立确认。
func InSHSZRange(id model.InstrumentID) bool {
	c := id.Code
	if id.Market != model.MarketCN || id.Asset != model.AssetStock || !six.MatchString(c) {
		return false
	}
	switch id.Venue {
	case model.VenueXSHG:
		switch c[:3] {
		case "600", "601", "603", "605", "688":
			return true
		}
	case model.VenueXSHE:
		return ("000001" <= c && c <= "000999") || ("001200" <= c && c <= "004999") || ("300001" <= c && c <= "301999")
	}
	return false
}
