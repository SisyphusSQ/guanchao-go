package fund

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Access 是当日该份额的一项业务状态。零值表示未确认。
type Access string

const (
	Open      Access = "open"
	Limited   Access = "limited"
	Suspended Access = "suspended"
)

func (a Access) valid() bool { return a == "" || a == Open || a == Limited || a == Suspended }

// Distribution 是净值日除息的现金分红。单位为每 PerShares 份基金的货币主单位。
type Distribution struct {
	Cash      model.Decimal
	PerShares model.Decimal
}

// NetValues 保存普通份额净值。金额以一份为单位。来源报告的日变化用小数比率，
// ChangeBasis 保留原口径。Dividend 为 nil 表示没有证据，已确认无分红须明确给零。
type NetValues struct {
	Unit, Cumulative *model.Decimal
	DailyChangeRatio *model.Decimal
	ChangeBasis      string
	Dividend         *Distribution
}

// MoneyValues 单列货币基金指标。IncomePerTenThousand 是当日每万份收益金额，
// Annualized7DayRatio 是来源的七日年化小数比率，Principal 是每份对应的本金。
// DailyReinvestmentRef 非空才表示有证据确认收益每日结转并再投。
type MoneyValues struct {
	IncomePerTenThousand, Annualized7DayRatio *model.Decimal
	Principal                                 *model.Decimal
	DailyReinvestmentRef                      string
}

// NAVRecord 是同一份额一个估值日的整行披露。Published 为这一版信息可用的时间，
// 不同版本整行替换。Values、Money 必须二选一。金额均使用 Currency 的货币主单位。
type NAVRecord struct {
	Key                      ShareKey
	Day                      model.Date
	Published                model.Publication
	Version                  string
	Currency                 model.Currency
	Subscription, Redemption Access
	Values                   *NetValues
	Money                    *MoneyValues
}

// NAV 保存同一来源的净值历史，份额和产品类别由基金目录在每个业务日核对。
type NAV struct {
	source    string
	directory *Directory
	data      map[ShareKey]map[model.Date][]NAVRecord
}

// NewNAV 录入自备净值，保留同份额、同日的历史版本。不得把不同口径的来源合并。
func NewNAV(source string, directory *Directory, records []NAVRecord) (*NAV, error) {
	if directory == nil || len(records) == 0 {
		return nil, model.ErrInvalidRequest
	}
	n := &NAV{source: source, directory: directory, data: map[ShareKey]map[model.Date][]NAVRecord{}}
	if n.meta(records[0].Key.Market, records[0].Day, records[0].Day).Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	for i, row := range records {
		if !row.valid() {
			return nil, model.NewError(model.ErrData, fmt.Errorf("invalid NAV row %d", i+1))
		}
		if n.data[row.Key] == nil {
			n.data[row.Key] = map[model.Date][]NAVRecord{}
		}
		history := n.data[row.Key][row.Day]
		if !slices.ContainsFunc(history, func(old NAVRecord) bool { return reflect.DeepEqual(row, old) }) {
			n.data[row.Key][row.Day] = append(history, row.clone())
		}
	}
	return n, nil
}

func (r NAVRecord) valid() bool {
	if r.Key.Validate() != nil || r.Day.Validate() != nil || r.Currency.Validate() != nil || strings.TrimSpace(r.Version) == "" ||
		!r.Subscription.valid() || !r.Redemption.valid() || (r.Values == nil) == (r.Money == nil) {
		return false
	}
	if _, err := model.LatestPublished([]model.VersionTimes{{Published: r.Published}}); err != nil {
		return false
	}
	// 本市场估值日开始前已确认公开的数字不可能是该日正式净值。其他市场不套用上海时区。
	if r.Key.Market == model.MarketCN {
		if at := r.Published.At; at != nil {
			day, err := model.DateAt(at.Time(), "Asia/Shanghai")
			if err != nil || day < r.Day {
				return false
			}
		} else {
			loc, err := time.LoadLocation("Asia/Shanghai")
			if err != nil {
				return false
			}
			start, err := time.ParseInLocation(time.DateOnly, string(r.Day), loc)
			if err != nil {
				return false
			}
			if visible, _ := r.Published.VisibleAt(start); visible {
				return false
			}
		}
	}
	if v := r.Values; v != nil {
		if v.Unit != nil && v.Unit.Sign() < 0 || v.Cumulative != nil && v.Cumulative.Sign() < 0 || v.DailyChangeRatio != nil && strings.TrimSpace(v.ChangeBasis) == "" {
			return false
		}
		return v.Dividend == nil || v.Dividend.Cash.Sign() >= 0 && v.Dividend.PerShares.Sign() > 0
	}
	return r.Money.Principal == nil || r.Money.Principal.Sign() > 0
}

func copyNAV[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func (r NAVRecord) clone() NAVRecord {
	r.Published = clonePublication(r.Published)
	if v := copyNAV(r.Values); v != nil {
		v.Unit, v.Cumulative = copyNAV(v.Unit), copyNAV(v.Cumulative)
		v.DailyChangeRatio, v.Dividend = copyNAV(v.DailyChangeRatio), copyNAV(v.Dividend)
		r.Values = v
	}
	if v := copyNAV(r.Money); v != nil {
		v.IncomePerTenThousand, v.Annualized7DayRatio = copyNAV(v.IncomePerTenThousand), copyNAV(v.Annualized7DayRatio)
		v.Principal = copyNAV(v.Principal)
		r.Money = v
	}
	return r
}

func (n *NAV) meta(m model.Market, start, end model.Date) model.Provenance {
	return model.Provenance{Source: n.source, Method: model.MethodCustom, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: m, Dates: &model.DateRange{Start: start, End: end}}}
}

// UsesDirectory 判断是否使用同一份额目录实例，便于跨域核对 ShareKey 的命名空间。
// 独立构建的相同内容目录不具备同一实例身份。
func (n *NAV) UsesDirectory(d *Directory) bool {
	return n != nil && d != nil && n.directory == d
}
