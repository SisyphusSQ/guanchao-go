package moneytree

import (
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const changedBJ model.Date = "2025-10-09"

// HistoricalCNY 是调用方逐券核实的人民币 A 股历史代码及适用区间。
// Reference 填公开证据编号。Original920 仅在已证实该券初始即使用 920 代码时填写。
// 当期身份或原码变化时须分段，不得按当前代码反推过去。
type HistoricalCNY struct {
	ID          model.InstrumentID
	Dates       model.DateRange
	Reference   string
	Original920 bool
}

// NewHistoricalClient 仅取已核实适用期内的未复权日线，不能混用 Config.ConfirmedCNY。
// 默认取单股文件。显式设置 ByDate 后只查日期截面，二者不会自动切换。
// 每次请求必须完全位于同一核实区间。文件不存在时不会换用其他代码、其他来源或其他口径。
// 配合 stock.QueryHistoricalDaily 使用，按同一套当期证券身份核对上市阶段及日期。
func NewHistoricalClient(config Config, confirmed []HistoricalCNY, options ...guanchao.Option) (*guanchao.Client, error) {
	if len(confirmed) == 0 || len(config.ConfirmedCNY) > 0 {
		return nil, model.ErrInvalidRequest
	}
	p := &provider{byDate: config.ByDate, gate: make(chan struct{}, 1), observe: config.Observe, symbols: make(map[string]bool), periods: make(map[string][]model.DateRange)}
	for _, v := range confirmed {
		sym := historicalSymbol(v.ID)
		if sym == "" || v.Dates.Validate() != nil || strings.TrimSpace(v.Reference) == "" || !v.validPeriod() {
			return nil, model.ErrInvalidRequest
		}
		p.symbols[sym] = true
		p.periods[sym] = append(p.periods[sym], v.Dates)
	}
	return registerDaily(config, p, options)
}

func historicalSymbol(id model.InstrumentID) string {
	if id.Market == model.MarketCN && id.Venue == model.VenueBJSE && id.Asset == model.AssetStock && sourceSymbol.MatchString(id.Code+".BJ") &&
		(strings.HasPrefix(id.Code, "43") || strings.HasPrefix(id.Code, "83") || strings.HasPrefix(id.Code, "87")) {
		return id.Code + ".BJ"
	}
	return symbol(id)
}

func (v HistoricalCNY) validPeriod() bool {
	if v.ID.Venue != model.VenueBJSE {
		return !v.Original920
	}
	if !strings.HasPrefix(v.ID.Code, "920") {
		return !v.Original920 && v.Dates.Start >= "2021-11-15" && v.Dates.End < changedBJ
	}
	return v.Dates.Start >= changedBJ || v.Original920 && v.Dates.Start >= "2024-05-30"
}
