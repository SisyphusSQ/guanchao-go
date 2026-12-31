package index

import (
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Profile 是一个来源的当前场所行情标识，不能单独确定 Key、编制方或可得历史。
// ReportedListingDate 原样保留来源的 listing_date，不作指数基日或发布日期解读。
type Profile struct {
	ID                  model.InstrumentID
	Symbol              string
	Name                string
	Zone                string
	Version             string
	ReportedListingDate model.Date `json:",omitempty"`
}

func listScope(venue model.Venue) (guanchao.Scope, error) {
	if venue != model.VenueXSHG && venue != model.VenueXSHE && venue != model.VenueBJSE {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return guanchao.Scope{Market: model.MarketCN, Venue: venue, Asset: model.AssetIndex, Granularity: "snapshot"}, nil
}

var listEndpoint = guanchao.NewEndpoint[model.Venue, Profile]("index.list", listScope)

var detailEndpoint = guanchao.NewEndpoint[model.InstrumentID, Profile]("index.detail", detailScope)

func detailScope(id model.InstrumentID) (guanchao.Scope, error) {
	if id.Market != model.MarketCN || id.Asset != model.AssetIndex || len(id.Code) != 6 || strings.Trim(id.Code, "0123456789") != "" {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return listScope(id.Venue)
}

// ListEndpoint 按单个交易场所读取来源当前提供的指数名录。
func ListEndpoint() *guanchao.Endpoint[model.Venue, Profile] { ep := *listEndpoint; return &ep }

// DetailEndpoint 按含场所及类型的完整指数标识读取当前资料，不接受裸码或股票。
func DetailEndpoint() *guanchao.Endpoint[model.InstrumentID, Profile] {
	ep := *detailEndpoint
	return &ep
}
