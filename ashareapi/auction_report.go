package ashareapi

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// AuctionPhase 只表示来源定义的开盘竞价时间段，不表示实际委托状态或交易权限。
type AuctionPhase string

const (
	// AuctionCancelable 指 09:15 至 09:20 前。
	AuctionCancelable AuctionPhase = "before_0920"
	// AuctionLocked 指 09:20 至 09:25 前。
	AuctionLocked AuctionPhase = "from_0920"
	// AuctionCutoff 表示 09:25 边界的点，边界价不能替代来源单列的撮合价。
	AuctionCutoff AuctionPhase = "cutoff"
)

// AuctionPoint 保留来源顺序和同标签多条观察。Price 是人民币原报点价。
// Volume 在当日分时为累计原数，历史回放的累计口径未证实。两者均无已知数量单位。
// Stage 是来源未公开含义的原始标记。未知交易日时只保留 Clock，不生成 At。
type AuctionPoint struct {
	Clock                string
	At                   *model.Instant
	Phase                AuctionPhase
	Stage, Price, Volume *model.Decimal
}

// AuctionReport 只包含同一次响应。Date 可能只来自历史请求，未知时留空。
// ReportedOpen 是来源单列的开盘撮合价。MatchObserved 仅表示本次接收时可核实
// 竞价已结束且撮合价为正，不代表精确公布时间。BidLots 为手，NetAmount 为人民币资金净额。
type AuctionReport struct {
	AccountDelivery
	ID                    model.InstrumentID
	Mode                  Product
	Symbol, Zone, Version string
	Date                  model.Date `json:",omitempty"`
	DateEchoed            bool
	CalendarVersion       string
	Points                []AuctionPoint

	ReportedOpen, PreviousClose *model.Decimal
	UpperLimit, LowerLimit      *model.Decimal
	Highest, Lowest             *model.Decimal
	TouchedUpper, TouchedLower  *bool
	MatchObserved               bool
	BidLots, NetAmount          *model.Decimal
}

type auctionIdentity struct {
	Code, Date string
}

type auctionMeta struct {
	auctionIdentity
	Open     json.RawMessage `json:"open_px"`
	Previous json.RawMessage `json:"preclose_px"`
	Upper    json.RawMessage `json:"up_px"`
	Lower    json.RawMessage `json:"down_px"`
	High     json.RawMessage `json:"hprice"`
	Low      json.RawMessage `json:"lprice"`
	HitUpper *bool           `json:"is_limit_up"`
	HitLower *bool           `json:"is_limit_down"`
}

func (q AuctionQuery) decodeAuction(raw accountResponse) (guanchao.Page[AuctionReport], error) {
	var page guanchao.Page[AuctionReport]
	out := &page.Result
	precision := model.PrecisionUnknown
	if q.Mode == OpeningHistory {
		precision = model.PrecisionSecond
	}
	if q.Mode == OpeningAuction {
		precision = model.PrecisionMinute
	}
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Collected: &raw.Received, Precision: precision, Coverage: model.Coverage{Market: q.ID.Market}}
	if q.Date != "" {
		out.Meta.Coverage.Dates = &model.DateRange{Start: q.Date, End: q.Date}
	}
	v := AuctionReport{AccountDelivery: raw.AccountDelivery, ID: q.ID, Mode: q.Mode, Symbol: q.code(), Zone: minuteZone, Version: "ashareapi-v1.auction", Date: q.Date}
	fail := func(field string, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, model.Failure{Instrument: &q.ID, Object: field, Coverage: out.Meta.Coverage, Err: model.NewError(kind, cause)})
	}
	if raw.limited() {
		fail("rate", model.ErrRateLimited, nil)
	}
	if raw.ServiceStale || raw.Degraded {
		fail("cache", model.ErrNotCovered, nil)
	}
	var meta auctionMeta
	var fields any = &meta
	if q.Mode == OpeningVolume {
		fields = &meta.auctionIdentity
	}
	var rows []json.RawMessage
	if len(raw.Meta) > 0 && strictjson.DecodeExtensible(raw.Meta, fields) != nil || meta.Code != "" && meta.Code != v.Symbol ||
		meta.Date != "" && (model.Date(meta.Date).Validate() != nil || q.Date != "" && meta.Date != string(q.Date)) ||
		json.Unmarshal(raw.Data, &rows) != nil || q.Mode == OpeningVolume && len(rows) > 1 {
		fail("response", model.ErrProtocol, nil)
		out.Completeness = model.Failed
		return page, nil
	}
	if len(rows) == 0 && len(raw.Meta) == 0 {
		out.Completeness = model.NotCovered
		if len(out.Failures) > 0 {
			out.Completeness = model.Failed
		}
		return page, nil
	}
	if meta.Date != "" {
		v.Date = model.Date(meta.Date)
		v.DateEchoed = true
	}
	var period model.TimeRange
	today, _ := model.DateAt(raw.Received.Time(), minuteZone)
	if v.Date == "" {
		fail("day", model.ErrNotCovered, model.ErrTimeUncertain)
	} else {
		day, session, err := q.session(v.Date, raw.Received.Time())
		if err != nil {
			fail("session", model.ErrNotCovered, err)
		} else if v.Date > today {
			fail("day", model.ErrData, model.ErrInvalidTime)
		} else {
			v.CalendarVersion = day.Version
			period = session
			if q.Mode != OpeningHistory && v.Date != today {
				fail("day", model.ErrNotCovered, model.ErrTimeUncertain)
			}
		}
	}
	read := func(field string, data json.RawMessage, optional, allowNegative bool) *model.Decimal {
		if optional && data == nil {
			return nil
		}
		n, err := rawNumber(data)
		if err != nil {
			fail(field, err.Kind, err)
			return nil
		}
		if !allowNegative && n.Sign() < 0 {
			fail(field, model.ErrData, model.ErrInvalidValue)
		}
		return n
	}
	v.ReportedOpen = read("open_px", meta.Open, true, false)
	v.PreviousClose = read("preclose_px", meta.Previous, true, false)
	v.UpperLimit = read("up_px", meta.Upper, true, false)
	v.LowerLimit = read("down_px", meta.Lower, true, false)
	v.Highest = read("hprice", meta.High, true, false)
	v.Lowest = read("lprice", meta.Low, true, false)
	v.TouchedUpper, v.TouchedLower = meta.HitUpper, meta.HitLower
	if !period.End.IsZero() && v.Mode != OpeningVolume && !raw.Received.Time().Before(period.End) && (v.ReportedOpen == nil || v.ReportedOpen.Sign() <= 0) {
		fail("opening_match", model.ErrNotCovered, nil)
	}
	if v.ReportedOpen != nil && v.ReportedOpen.Sign() > 0 && !period.End.IsZero() {
		loc, err := time.LoadLocation(minuteZone)
		if err != nil {
			return page, err
		}
		if period.End.In(loc).Format(time.TimeOnly) != "09:25:00" {
			fail("open_px", model.ErrNotCovered, model.ErrTimeUncertain)
		} else if raw.Received.Time().Before(period.End) {
			fail("open_px", model.ErrData, model.ErrInvalidTime)
		} else if !raw.Degraded && !raw.ServiceStale && (q.Mode == OpeningHistory || v.Date == today) {
			v.MatchObserved = true
		}
	}
	if len(rows) == 0 {
		fail("rows", model.ErrNotCovered, nil)
	}
	for i, r := range rows {
		var x struct {
			Code, Time           string
			Price, Volume, Stage json.RawMessage
			Lots                 json.RawMessage `json:"bid_volume"`
			Net                  json.RawMessage `json:"bid_amount"`
		}
		label := fmt.Sprintf("row.%d.", i+1)
		if strictjson.DecodeExtensible(r, &x) != nil || x.Code != "" && x.Code != q.code() {
			fail(label+"record", model.ErrProtocol, nil)
			continue
		}
		if q.Mode == OpeningVolume {
			v.BidLots = read("bid_volume", x.Lots, false, false)
			v.NetAmount = read("bid_amount", x.Net, false, true)
			continue
		}
		point, err := v.point(x.Time, period)
		if err != nil {
			fail(label+"time", model.ErrData, err)
			continue
		}
		point.Price = read(label+"price", x.Price, false, false)
		point.Volume = read(label+"volume", x.Volume, false, false)
		point.Stage = read(label+"stage", x.Stage, true, true)
		v.Points = append(v.Points, point)
	}
	if len(v.Points) > 0 {
		fail("volume.unit", model.ErrNotCovered, model.ErrUnitMismatch)
	}
	out.Records = []model.Record[AuctionReport]{{Value: v}}
	out.Completeness = model.Complete
	if len(out.Failures) > 0 {
		out.Completeness = model.Partial
	}
	return page, nil
}
