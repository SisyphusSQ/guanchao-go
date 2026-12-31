package fund

import (
	"context"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ReportedNAV 保留境内基金原报。无 Venue 时 Code 是来源份额代码，有 Venue 时是 ETF 交易代码。
// 金额以已核币种的主单位计，每一份。两列分开报告时不自动拼接。Announced 仅为来源公告日。
type ReportedNAV struct {
	Code             string
	Venue            model.Venue
	Day              model.Date
	Zone             string
	Currency         model.Currency
	Unit, Cumulative *model.Decimal
	Announced        model.Date `json:",omitempty"`
}

// Disclose 按净值日和信息截止点核实目录，将已独立确认本版披露时间和版本的原报变成整行。
// 不从公告日、净值日期、采集时刻或更新标志推定本版公开时间。校验通过后可交给 NewNAV。
func (v ReportedNAV) Disclose(ctx context.Context, d *Directory, asOf time.Time, published model.Publication, version string) (NAVRecord, error) {
	if d == nil || v.Zone != "Asia/Shanghai" || v.Day.Validate() != nil || v.Code == "" || v.Currency.Validate() != nil || asOf.IsZero() {
		return NAVRecord{}, model.ErrInvalidRequest
	}
	visible, err := published.VisibleAt(asOf)
	if err != nil {
		return NAVRecord{}, err
	}
	if !visible {
		return NAVRecord{}, NotPublished
	}
	if v.Announced != "" {
		dates, err := published.DatesIn(v.Zone)
		if err != nil || v.Announced.Validate() != nil || v.Announced < v.Day || dates.End < v.Announced {
			return NAVRecord{}, model.ErrInvalidTime
		}
		if dates.Start < v.Announced {
			return NAVRecord{}, model.ErrTimeUncertain
		}
	}
	if v.Unit == nil && v.Cumulative == nil {
		return NAVRecord{}, MissingNAV
	}
	q := Query{Market: model.MarketCN, Day: v.Day, AsOf: asOf}
	if v.Venue == "" {
		q.ShareCode = v.Code
	} else {
		q.TradingCode, q.Venue, q.Channel = v.Code, v.Venue, Exchange
	}
	c, err := d.Resolve(ctx, q)
	if err != nil {
		return NAVRecord{}, err
	}
	key, err := c.Key()
	if err != nil {
		return NAVRecord{}, err
	}
	if v.Venue != "" && !slices.Contains(c.Product.Categories, ETF) {
		return NAVRecord{}, DifferentCategory
	}
	r := NAVRecord{Key: key, Day: v.Day, Currency: v.Currency, Published: published, Version: version, Values: &NetValues{Unit: v.Unit, Cumulative: v.Cumulative}}
	if !r.valid() || v.Unit != nil && v.Unit.Sign() == 0 || v.Cumulative != nil && v.Cumulative.Sign() == 0 {
		return NAVRecord{}, InvalidNAV
	}
	if cause := r.check(c); cause != "" {
		return NAVRecord{}, cause
	}
	return r.clone(), nil
}
