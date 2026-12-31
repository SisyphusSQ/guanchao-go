package massive

import (
	"context"
	"encoding/json"
	"net/url"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// Session 保留一个原报场次，Day 是来源明确标出的 session_end_date。
// WindowStart 是原报聚合窗口的开始，不能当作实际首笔交易或最后成交时刻。
// Close 为窗口内末笔价，Settlement 为另报的场次结算价，均不保证已定稿。
// Volume 为合约份数，Transactions 为成交笔数。缺字段留空并在结果中定位。
type Session struct {
	Contract                           Contract
	Day                                model.Date
	Received                           model.Instant
	WindowStart                        *model.Instant
	Open, High, Low, Close, Settlement *model.Decimal
	Volume, Transactions               *int64
	Delayed                            bool
}

func (c Contract) describe() (guanchao.Scope, error) {
	spec, month, err := c.expected()
	if err != nil {
		return guanchao.Scope{}, err
	}
	if c.conflict(spec, month) || c.Received.Time().IsZero() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if c.Active == nil || !*c.Active || c.LastTrade == nil || c.Truncated || c.Day >= "2025-03-12" && c.Type == "" {
		return guanchao.Scope{}, model.ErrNotCovered
	}
	return c.Query.describe()
}

var sessionEndpoint = guanchao.NewEndpoint[Contract, Session]("commodity.session", Contract.describe)

// SessionEndpoint 按调用方已核实的当日合约读取一场原报。不会另发档案请求。
func SessionEndpoint() *guanchao.Endpoint[Contract, Session] {
	ep := *sessionEndpoint
	return &ep
}

type rawSession struct {
	Ticker                                       string     `json:"ticker"`
	Day                                          model.Date `json:"session_end_date"`
	Start                                        *int64     `json:"window_start"`
	Open, High, Low, Close, Volume, Transactions json.RawMessage
	Settlement                                   json.RawMessage `json:"settlement_price"`
}

func session(ctx context.Context, c Contract, cursor string) (guanchao.Page[Session], error) {
	if _, err := c.describe(); err != nil {
		return guanchao.Page[Session]{}, err
	}
	// Massive 要求用交易日前一自然日选择 1session，不能按上海日期或最新行情选取。
	start, err := c.Day.AddDays(-1)
	if err != nil {
		return guanchao.Page[Session]{}, err
	}
	params := url.Values{"resolution": {"1session"}, "window_start": {string(start)}, "limit": {"2"}}
	return one(ctx, cursor, "aggs/"+c.Ticker, params, c.Day, func(raw json.RawMessage, r *model.Result[Session], delayed bool) (Session, error) {
		var row rawSession
		if json.Unmarshal(raw, &row) != nil {
			return Session{}, model.ErrProtocol
		}
		if row.Ticker != c.Ticker || row.Day != c.Day {
			return Session{}, model.ErrData
		}
		v := Session{Contract: c, Day: row.Day, Received: *r.Meta.Collected, Delayed: delayed}
		if row.Start == nil {
			fail(r, "window_start", model.ErrNotCovered)
		} else {
			stamp := time.Unix(0, *row.Start).UTC()
			if stamp.Format(time.DateOnly) != string(start) || stamp.After(r.Meta.Collected.Time()) {
				return Session{}, model.ErrData
			}
			t, err := model.ParseInstant(stamp.Format("2006-01-02T15:04:05.000000000Z07:00"))
			if err != nil {
				return Session{}, model.ErrData
			}
			v.WindowStart = &t
		}
		v.Open = price(r, "open", row.Open)
		v.High = price(r, "high", row.High)
		v.Low = price(r, "low", row.Low)
		v.Close = price(r, "close", row.Close)
		v.Settlement = price(r, "settlement_price", row.Settlement)
		v.Volume = count(r, "volume", row.Volume)
		v.Transactions = count(r, "transactions", row.Transactions)
		if v.badRange() {
			fail(r, "ohlc", model.ErrData)
		}
		return v, nil
	})
}

func (v Session) badRange() bool {
	for _, p := range []*model.Decimal{v.Open, v.Close, v.High} {
		if p != nil && (v.High != nil && p.Cmp(*v.High) > 0 || v.Low != nil && p.Cmp(*v.Low) < 0) {
			return true
		}
	}
	return false
}

func price(r *model.Result[Session], label string, raw json.RawMessage) *model.Decimal {
	if len(raw) == 0 || string(raw) == "null" {
		fail(r, label, model.ErrNotCovered)
		return nil
	}
	n, err := (table.Cell{Raw: string(raw)}).Decimal()
	if err != nil {
		fail(r, label, model.ErrData)
		return nil
	}
	return &n
}

func count(r *model.Result[Session], label string, raw json.RawMessage) *int64 {
	if len(raw) == 0 || string(raw) == "null" {
		fail(r, label, model.ErrNotCovered)
		return nil
	}
	var n int64
	if json.Unmarshal(raw, &n) != nil || n < 0 {
		fail(r, label, model.ErrData)
		return nil
	}
	return &n
}
