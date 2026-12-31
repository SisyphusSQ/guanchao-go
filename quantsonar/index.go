package quantsonar

import (
	"context"
	"net/url"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/index"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// IndexQuery 只查一个已核实的场所指数和交易日。不能用当前别名猜测历史代码。
type IndexQuery struct {
	ID  model.InstrumentID
	Day model.Date
}

func (q IndexQuery) symbol() string {
	switch q.ID.Venue {
	case model.VenueXSHG:
		return q.ID.Code + ".SH"
	case model.VenueXSHE:
		return q.ID.Code + ".SZ"
	case model.VenueBJSE:
		return q.ID.Code + ".BJ"
	}
	return ""
}

func (q IndexQuery) describe() (guanchao.Scope, error) {
	day := index.ReportedDailyRequest{ID: q.ID, Days: []model.Date{q.Day}}
	if err := day.Validate(); err != nil {
		return guanchao.Scope{}, err
	}
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "day", Dates: &model.DateRange{Start: q.Day, End: q.Day}}, nil
}

func (q IndexQuery) parameters() (url.Values, model.Provenance) {
	dates := model.DateRange{Start: q.Day, End: q.Day}
	args := url.Values{"symbol": {q.symbol()}, "trade_date": {strings.ReplaceAll(string(q.Day), "-", "")}}
	meta := model.Provenance{Source: Source, Origin: model.OriginRaw, Method: model.MethodOnline, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: q.ID.Market, Dates: &dates}}
	return args, meta
}

func registerIndex[T any](c *guanchao.Client, ep *guanchao.Endpoint[IndexQuery, T], f func(context.Context, IndexQuery, string) (guanchao.Page[T], error)) error {
	var scopes []guanchao.Scope
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		scopes = append(scopes, guanchao.Scope{Market: model.MarketCN, Venue: venue, Asset: model.AssetIndex, Granularity: "day"})
	}
	return guanchao.RegisterFor(c, ep, Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, f), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}
