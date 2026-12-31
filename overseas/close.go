// Package overseas 将港美股票的日线原报与已知的常规交易时段分别记录。
package overseas

import (
	"errors"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/regular"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// LatestRegular 返回截止时最近已结束常规时段的交易日及结束边界。
// 仅按当时可见的日历计算，不推定行情在截止时已可取得。
func LatestRegular(cal *calendar.Calendar, cutoff time.Time) (calendar.Day, time.Time, error) {
	return regular.Latest(cal, cutoff)
}

// CloseRequest 按完整场所标识和严格升序的当地交易日查询原报。
// Calendar 为调用方提供的同一市场日历，须能核对每个指定日期的常规结束边界。
type CloseRequest struct {
	ID       model.InstrumentID
	Days     []model.Date
	Calendar *calendar.Calendar
}

func (q CloseRequest) describe() (guanchao.Scope, error) {
	if q.Calendar == nil || q.ID.Validate() != nil || len(q.Days) == 0 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	info := q.Calendar.Info()
	if info.Market != q.ID.Market || info.Venue != q.ID.Venue {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if q.ID.Asset != model.AssetStock {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	for i, d := range q.Days {
		if d.Validate() != nil || i > 0 && d <= q.Days[i-1] {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
	}
	dates := model.DateRange{Start: q.Days[0], End: q.Days[len(q.Days)-1]}
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "day", Dates: &dates}, nil
}

// ReportedClose 保留来源交易日零点的毫秒标签 TimestampMS、日历常规结束
// 边界 RegularEnd 和实际接收时刻 Received。三者均不代表首发或定稿时间。
// Close 是每股原价。日历仅确认交易时段，不证明来源的成交统计范围。
type ReportedClose struct {
	ID                    model.InstrumentID
	Day                   model.Date
	Zone, Symbol, Version string
	TimestampMS           int64
	RegularEnd            time.Time
	Received              model.Instant
	Basis                 stock.PriceBasis
	Status                stock.BarStatus
	Close                 model.Value
}

// ErrMissingClose 表示指定交易日缺少日线或收盘价。
var ErrMissingClose = errors.New("overseas: missing daily close")

var reportedClose = guanchao.NewEndpoint[CloseRequest, ReportedClose]("overseas.reported_close", CloseRequest.describe)

// ReportedCloseEndpoint 读取来源当前提供的已结束交易日原报，不使用最近报价代填。
func ReportedCloseEndpoint() *guanchao.Endpoint[CloseRequest, ReportedClose] {
	ep := *reportedClose
	return &ep
}
