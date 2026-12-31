// Package ddbsample 只读 DolphinDB 导入教程公开的 2013-01-04 沪深股票明细。
// 直接读取一只股票的历史 CSV，无需数据库服务。它不提供实时行情或逐笔证明。
package ddbsample

import (
	"bytes"
	"context"
	"net/http"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/tradecsv"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

const (
	// Source 是个人研究用途的内置来源。
	Source = "ddbsample"
	// Day 是该教材旧格式归档的唯一业务日。
	Day model.Date = "2013-01-04"
	// Version 对应固定的公开 ZIP 目录版本。
	Version = "ddb-20130104-eba85651"
)

// Window 返回教材的上海自然日范围。调用方可缩小 Times，不会改变源文件或其粒度。
// 披露于该日的证券身份须由调用方核实。
func Window(id model.InstrumentID) stock.EventWindow {
	start := time.Date(2013, 1, 4, 0, 0, 0, 0, time.FixedZone("Asia/Shanghai", 8*3600))
	return stock.EventWindow{ID: id, Day: Day, Version: Version, Times: model.TimeRange{Start: start, End: start.AddDate(0, 0, 1)}}
}

// NewClient 创建单件读取客户端，不联网。使用 stock.QueryTradeDetails，
// 选择 Source、model.MethodOnline 及 admission.PersonalResearch。
// 实例内串行访问，不接收登录信息、环境代理或自定义下载地址。
func NewClient(options ...guanchao.Option) (*guanchao.Client, error) {
	return newClient(&http.Transport{DisableCompression: true, DisableKeepAlives: true}, tutorial, time.Second, options...)
}

func newClient(tr http.RoundTripper, ref archive, interval time.Duration, options ...guanchao.Option) (*guanchao.Client, error) {
	p := &provider{transport: tr, archive: ref, interval: interval, gate: make(chan struct{}, 1)}
	c := guanchao.NewClient(options...)
	var scopes []guanchao.Scope
	for _, v := range []model.Venue{model.VenueXSHG, model.VenueXSHE} {
		span := Window(model.InstrumentID{}).Times
		scopes = append(scopes, guanchao.Scope{Market: model.MarketCN, Venue: v, Asset: model.AssetStock, Granularity: "trade_detail", Times: &span})
	}
	if err := guanchao.Register(c, stock.TradeDetailEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, p.fetch)); err != nil {
		return nil, err
	}
	return c, nil
}

func (p *provider) fetch(ctx context.Context, q stock.EventWindow, cursor string) (guanchao.Page[stock.TradeDetail], error) {
	var page guanchao.Page[stock.TradeDetail]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	if q.Version != Version || q.Day != Day || !ashare.InSHSZRange(q.ID) {
		return page, model.ErrNotCovered
	}
	prefix := "SZ"
	if q.ID.Venue == model.VenueXSHG {
		prefix = "SH"
	}
	body, err := p.file(ctx, "2013/20130104/"+prefix+q.ID.Code+"_20130104.csv")
	if err != nil {
		return page, err
	}
	collected, err := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return page, err
	}
	// 教材将旧格式的量乘 100 转到股，金额原值映射。这里保留手和人民币元，
	// 不作倍率换算、推断方向或用另一份日线补值。依据见 docs/stock-intraday.md。
	details, err := tradecsv.ReadDetails(bytes.NewReader(body), tradecsv.DetailOptions{
		ID: q.ID, Day: Day, Version: Version, Encoding: table.GBK,
		Currency: model.CurrencyCNY, VolumeUnit: model.UnitLot, AmountUnit: model.UnitCurrency,
	})
	if err != nil {
		return page, err
	}
	page.Info.Snapshot = Version
	page.Result.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionSecond,
		Coverage: model.Coverage{Market: q.ID.Market, Times: &q.Times}, Collected: &collected}
	page.Result.Completeness = model.Complete
	for _, d := range details.Rows {
		if err := ctx.Err(); err != nil {
			return guanchao.Page[stock.TradeDetail]{}, err
		}
		if q.Times.Contains(d.At.Time()) {
			page.Result.Records = append(page.Result.Records, model.Record[stock.TradeDetail]{Value: d})
		}
	}
	return page, nil
}
