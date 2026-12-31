package lixinger

import (
	"encoding/json"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/rate"
)

const (
	// InterestRates 是大陆利率产品，仅选择 Shibor 和 LPR。列入 Products 前须核实
	// 对应基准数据的正规取得渠道及授权覆盖本接口和本人用途，不只核实账户权限。
	InterestRates Product = "interest-rates"
	// NationalDebt 是独立的国债产品，仅选择大陆国债收益率。
	NationalDebt Product = "national-debt"
)

// ReportedRate 是理杏仁一项境内利率的原报。Date 为北京时间数据日，
// 未给出实际发布时间、适用期间和修订版本。Raw 未假定比例单位。
type ReportedRate struct {
	Product Product
	Metric  string
	Date    model.Date
	Zone    string
	Family  string
	Tenor   string
	Raw     model.Decimal
	// Schedule 是按数据日匹配的人民币报价规则，国债为空。规则时刻不能替代实际披露。
	Schedule *rate.Rule
}

// Percent 仅在持有人已独立确认原值单位后，将比率、百分值或基点换算为百分值。
func (r ReportedRate) Percent(confirmedUnit model.Unit) (model.Conversion, error) {
	switch confirmedUnit {
	case model.UnitRatio, model.UnitPercent, model.UnitBasisPoint:
		return (model.Value{Number: &r.Raw, Unit: confirmedUnit}).Convert(model.UnitPercent, nil)
	default:
		return model.Conversion{}, model.ErrInvalidUnit
	}
}

var rateMetrics = map[string]struct {
	product       Product
	family, tenor string
}{
	"shibor_on": {InterestRates, "Shibor", "ON"},
	"shibor_w1": {InterestRates, "Shibor", "1W"},
	"shibor_w2": {InterestRates, "Shibor", "2W"},
	"shibor_m1": {InterestRates, "Shibor", "1M"},
	"shibor_m3": {InterestRates, "Shibor", "3M"},
	"shibor_m6": {InterestRates, "Shibor", "6M"},
	"shibor_m9": {InterestRates, "Shibor", "9M"},
	"shibor_y1": {InterestRates, "Shibor", "1Y"},
	"lpr_y1":    {InterestRates, "LPR", "1Y"},
	"lpr_y5":    {InterestRates, "LPR", "5YPlus"},
	"tcm_m3":    {NationalDebt, "treasury", "3M"},
	"tcm_m6":    {NationalDebt, "treasury", "6M"},
	"tcm_y1":    {NationalDebt, "treasury", "1Y"},
	"tcm_y2":    {NationalDebt, "treasury", "2Y"},
	"tcm_y3":    {NationalDebt, "treasury", "3Y"},
	"tcm_y5":    {NationalDebt, "treasury", "5Y"},
	"tcm_y7":    {NationalDebt, "treasury", "7Y"},
	"tcm_y10":   {NationalDebt, "treasury", "10Y"},
	"tcm_y20":   {NationalDebt, "treasury", "20Y"},
	"tcm_y30":   {NationalDebt, "treasury", "30Y"},
}

var interestRateEP = macroEndpoint[ReportedRate]("rate.reported_interest", "day", func(m string) bool { return rateMetrics[m].product == InterestRates })
var treasuryYieldEP = macroEndpoint[ReportedRate]("rate.reported_treasury", "day", func(m string) bool { return rateMetrics[m].product == NationalDebt })

// InterestRateEndpoint 读取大陆 LPR 与 Shibor 原报，不将观察日视为已发布时点。
func InterestRateEndpoint() *gc.Endpoint[MacroQuery, ReportedRate] { ep := *interestRateEP; return &ep }

// TreasuryYieldEndpoint 读取大陆国债各期限原报，不插值、不拼接其他曲线。
func TreasuryYieldEndpoint() *gc.Endpoint[MacroQuery, ReportedRate] {
	ep := *treasuryYieldEP
	return &ep
}

func registerRates(c *gc.Client, p Product) error {
	ep := interestRateEP
	if p == NationalDebt {
		ep = treasuryYieldEP
	}
	return registerMacro(c, p, ep, "day", readRate)
}

func readRate(day model.Date, fields map[string]json.RawMessage) (metricReader[ReportedRate], error) {
	// 日频利率的响应契约包含地区回显，必须核实来自大陆。
	if len(fields["areaCode"]) == 0 {
		return nil, model.ErrProtocol
	}
	return func(metric string) (ReportedRate, error) {
		n, err := decimal(fields[metric])
		if err != nil {
			return ReportedRate{}, err
		}
		if n == nil {
			return ReportedRate{}, model.ErrNotCovered
		}
		info := rateMetrics[metric]
		r := ReportedRate{Product: info.product, Metric: metric, Date: day, Zone: zone, Family: info.family, Tenor: info.tenor, Raw: *n}
		if info.product == InterestRates {
			rule, err := rate.Describe(rate.Product(info.family), rate.Tenor(info.tenor), day)
			if err != nil {
				return ReportedRate{}, model.NewError(model.ErrNotCovered, err)
			}
			r.Schedule = &rule
		}
		return r, nil
	}, nil
}
