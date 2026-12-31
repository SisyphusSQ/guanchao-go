package etf

import (
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ListingRequest 按沪深单一交易场所查 ETF。Code 为空取本场所目录，否则须为六位交易代码。
type ListingRequest struct {
	Venue model.Venue
	Code  string
}

// ReportedListing 是来源当前提供的 ETF 场内证券标识。ReportedListingDate 仅保留
// 来源所报上市日，未知时为空。产品、份额和存续区间须另用已核实的目录解析。
type ReportedListing struct {
	ID                  model.InstrumentID
	Name, Symbol        string
	Zone, Version       string
	ReportedListingDate model.Date `json:",omitempty"`
}

func (q ListingRequest) describe() (guanchao.Scope, error) {
	if q.Venue == "" || q.Code != "" && (len(q.Code) != 6 || strings.Trim(q.Code, "0123456789") != "") {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if q.Venue != model.VenueXSHG && q.Venue != model.VenueXSHE {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	return scope(q.Venue, Snapshot, nil), nil
}

var reportedListing = guanchao.NewEndpoint[ListingRequest, ReportedListing]("etf.reported_listing", ListingRequest.describe)

// ReportedListingEndpoint 查询当前场内 ETF 目录或精确单券，不提供历史时点的份额身份。
func ReportedListingEndpoint() *guanchao.Endpoint[ListingRequest, ReportedListing] {
	ep := *reportedListing
	return &ep
}
