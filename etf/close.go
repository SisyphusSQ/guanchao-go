package etf

import (
	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/fundseries"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// MissingClose 表示指定交易日没有可用的收盘价，不能补入前一日。
const MissingClose Issue = "missing_close"

// CloseRequest 按已核实的人民币 ETF 和递增且不重复的业务日查询原始收盘。
// 不推断哪些工作日应交易。
type CloseRequest struct {
	ID   model.InstrumentID
	Days []model.Date
}

func (q CloseRequest) describe() (guanchao.Scope, error) {
	dates, err := fundseries.Range(q.Days)
	if err != nil {
		return guanchao.Scope{}, err
	}
	if err = fundseries.Candidate(q.ID); err != nil {
		return guanchao.Scope{}, err
	}
	return scope(q.ID.Venue, Daily, &dates), nil
}

// ReportedClose 是来源历史日线中的原始收盘价，按人民币元每份。
// Version 标识接口口径，Received 是本次接收时刻。未定稿时不可直接算正式折溢价。
type ReportedClose struct {
	ID                    model.InstrumentID
	Day                   model.Date
	Zone, Symbol, Version string
	Received              model.Instant
	Basis                 stock.PriceBasis
	Status                stock.BarStatus
	Close                 model.Value
}

var reportedClose = guanchao.NewEndpoint[CloseRequest, ReportedClose]("etf.reported_close", CloseRequest.describe)

// ReportedCloseEndpoint 只查询日收盘，和已定稿的 Quote、盘中快照及 IOPV 分开。
func ReportedCloseEndpoint() *guanchao.Endpoint[CloseRequest, ReportedClose] {
	ep := *reportedClose
	return &ep
}
