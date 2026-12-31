package fundseries

import (
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Candidate 核对沪深 ETF 候选代码段，实际挂牌及对应份额仍须经目录或公告确认。
func Candidate(id model.InstrumentID) error {
	if id.Validate() != nil || len(id.Code) != 6 || strings.Trim(id.Code, "0123456789") != "" {
		return model.ErrInvalidRequest
	}
	if id.Market != model.MarketCN || id.Asset != model.AssetETF {
		return model.ErrUnsupported
	}
	switch id.Venue {
	case model.VenueXSHG:
		if strings.HasPrefix(id.Code, "5") {
			return nil
		}
	case model.VenueXSHE:
		if strings.HasPrefix(id.Code, "15") || strings.HasPrefix(id.Code, "16") || strings.HasPrefix(id.Code, "18") {
			return nil
		}
	}
	return model.ErrUnsupported
}
