package meoz

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

type level2Request struct {
	Product Product `json:"apiname"`
	Fields  string  `json:"fields"`
	Params  struct {
		Symbol string `json:"symbol"`
		Date   string `json:"tradedate"`
		Size   int    `json:"page_size"`
		Cursor string `json:"cursor,omitempty"`
	} `json:"params"`
}

func permittedLevel2(body []byte) bool {
	var req level2Request
	if strictjson.Decode(body, &req) != nil || req.Product != Level2Trades || req.Fields != level2Fields {
		return false
	}
	p := req.Params
	_, err := compactDate(p.Date)
	code, suffix, ok := strings.Cut(p.Symbol, ".")
	return err == nil && ok && len(code) == 6 && strings.Trim(code, "0123456789") == "" && (suffix == "SH" || suffix == "SZ" || suffix == "BJ") && p.Size >= 1 && p.Size <= 10000
}

func fetchLevel2(ctx context.Context, origin string, q Level2Query) (gc.Page[stock.TradeDetail], error) {
	var page gc.Page[stock.TradeDetail]
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return page, err
	}
	if q.Day > model.Date(time.Now().In(loc).Format(time.DateOnly)) {
		return page, model.ErrNotCovered
	}
	req := level2Request{Product: Level2Trades, Fields: level2Fields}
	req.Params.Symbol = q.ID.Code + map[model.Venue]string{model.VenueXSHG: ".SH", model.VenueXSHE: ".SZ", model.VenueBJSE: ".BJ"}[q.ID.Venue]
	req.Params.Date = compact(q.Day)
	req.Params.Size = q.PageSize
	page.Result = q.collect(ctx, loc, func(cursor string) ([]byte, model.Instant, error) {
		req.Params.Cursor = cursor
		body, err := json.Marshal(req)
		if err != nil {
			return nil, model.Instant{}, model.ErrInvalidRequest
		}
		r, err := gc.DoHTTP(ctx, gc.HTTPRequest{Method: http.MethodPost, URL: origin + "/api", ContentType: "application/json", Body: body, RequireAuth: true})
		if err != nil {
			return nil, model.Instant{}, err
		}
		at, err := quotereport.Received(r)
		return r.Body, at, err
	})
	return page, nil
}
