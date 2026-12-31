package nsdp

import (
	"regexp"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/macro/credit"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Series 标识主表中的一个统计行。指数是点位，不能直接当作增速。
type Series string

const (
	M1                     Series = "m1"                        // 月末狭义货币余额
	M2                     Series = "m2"                        // 月末广义货币余额
	GDPQuarterCurrent      Series = "gdp.quarter.current"       // 生产法当季现价
	GDPQuarterConstant2025 Series = "gdp.quarter.constant.2025" // 生产法当季 2025 年不变价
	GDPQuarterIndex        Series = "gdp.quarter.index"         // 生产法不变价，上年同季=100
	CPIBase2025            Series = "cpi.2025"                  // 居民消费价格，2025=100
	PPIBase2025            Series = "ppi.2025"                  // 工业生产者出厂价格，2025=100

	// 存款性公司概览的国内信贷及分项月末余额。各行独立披露，不作为人民币贷款或社融。
	DomesticCredit                Series = "domestic_credit"                   // 国内信贷
	NetClaimsOnGeneralGovernment  Series = "net_claims_on_general_government"  // 对政府债权（净）
	ClaimsOnNonFinancialSectors   Series = "claims_on_non_financial_sectors"   // 对非金融部门债权
	ClaimsOnOtherFinancialSectors Series = "claims_on_other_financial_sectors" // 对其他金融部门债权
)

// Observation 保留一格数值、统计范围和所在页的更新日期。
// LatestLabel 是该行最新期的原始期标。Previous 为真时 Period 根据该行频率
// 及前一期列含义推算。PageUpdated 不代表这个观察期的首发或修订时刻。
type Observation struct {
	Series      Series
	Frequency   macro.Frequency
	Basis       macro.Basis
	Base        string
	Money       *credit.Key `json:",omitempty"` // 仅 M1、M2，口径为期末余额
	Period      model.DateRange
	LatestLabel string
	Previous    bool
	PageUpdated model.Date
	Value       model.Conversion
}

const yuan = "100 Million Yuan"

type rowSpec struct {
	section, label, unit string
	frequency            macro.Frequency
	base                 string
}

var specs = map[Series]rowSpec{
	M1:                            {"depository", "Money(M1)", yuan, macro.Monthly, ""},
	M2:                            {"depository", "Money & Quasi Money(M2)", yuan, macro.Monthly, ""},
	DomesticCredit:                {"depository", "Domestic Credits", yuan, macro.Monthly, ""},
	NetClaimsOnGeneralGovernment:  {"depository", "- Net claims on general government", yuan, macro.Monthly, ""},
	ClaimsOnNonFinancialSectors:   {"depository", "- Claims on Non-financial Sectors", yuan, macro.Monthly, ""},
	ClaimsOnOtherFinancialSectors: {"depository", "- Claims on other Financial sectors", yuan, macro.Monthly, ""},
	GDPQuarterCurrent:             {"accounts", "GDP at current prices, by production approach", yuan, macro.Quarterly, "current prices"},
	GDPQuarterConstant2025:        {"accounts", "GDP at constant 2025 prices, by production approach", yuan, macro.Quarterly, "constant 2025 prices"},
	GDPQuarterIndex:               {"accounts", "Indices of GDP, at constant prices, by production approach", "the same quarter last year=100", macro.Quarterly, "the same quarter last year=100"},
	CPIBase2025:                   {"prices", "Consumer Price Index", "2025=100", macro.Monthly, "2025=100"},
	PPIBase2025:                   {"prices", "Producer Price Index (PPI) for the Industrial Sector", "2025=100", macro.Monthly, "2025=100"},
}

var grouped = regexp.MustCompile(`^[0-9]{1,3}(?:,[0-9]{3})+(?:\.[0-9]+)?$`)

func (r rowSpec) value(cell string) (model.Conversion, *model.QueryError) {
	var empty model.Conversion
	if cell == "" {
		return empty, model.NewError(model.ErrNotCovered, macro.ErrMissingValue)
	}
	if grouped.MatchString(cell) {
		cell = strings.ReplaceAll(cell, ",", "")
	}
	unit, target := model.UnitIndexPoint, model.UnitIndexPoint
	var currency model.Currency
	if r.unit == yuan {
		unit, target, currency = model.UnitHundredMillion, model.UnitCurrency, model.CurrencyCNY
	}
	v, err := model.ParseValue(cell, unit, currency)
	if err != nil {
		return empty, model.NewError(model.ErrParse, err)
	}
	x, err := v.Convert(target, nil)
	if err != nil {
		return empty, model.NewError(model.ErrData, err)
	}
	return x, nil
}

// 日期仅由最新期列和行频率决定。上一期按自然月或季回退，不使用页面更新日减一个月。
func (r rowSpec) start(label string) (time.Time, int, error) {
	v := key(label)
	if r.frequency == macro.Monthly {
		t, err := time.Parse("Jan-06", v)
		return t, 1, err
	}
	if len(v) != 5 || v[0] != 'q' || v[1] < '1' || v[1] > '4' || v[2] != '/' {
		return time.Time{}, 0, macro.ErrPeriod
	}
	year, err := time.Parse("06", v[3:])
	if err != nil {
		return time.Time{}, 0, macro.ErrPeriod
	}
	return time.Date(year.Year(), time.Month((v[1]-'1')*3+1), 1, 0, 0, 0, 0, time.UTC), 3, nil
}

func (s snapshot) selectRow(out *model.Result[Observation], id Series) {
	spec := specs[id]
	row, ok := s.rows[id]
	fail := func(suffix string, coverage model.Coverage, e *model.QueryError) {
		out.Completeness = model.Partial
		out.Failures = append(out.Failures, model.Failure{Object: string(id) + suffix, Coverage: coverage, Err: e})
	}
	switch {
	case !ok:
		fail("", out.Meta.Coverage, model.NewError(model.ErrNotCovered, macro.ErrUnknownSeries))
		return
	case row.duplicate:
		fail("", out.Meta.Coverage, model.NewError(model.ErrData, guanchao.ErrKeyConflict))
		return
	case !row.layout:
		fail("", out.Meta.Coverage, model.NewError(model.ErrProtocol, nil))
		return
	case key(row.unit) != key(spec.unit):
		fail("", out.Meta.Coverage, model.NewError(model.ErrData, model.ErrUnitMismatch))
		return
	}
	start, width, err := spec.start(row.label)
	if err != nil || model.Date(start.AddDate(0, width, -1).Format(time.DateOnly)) > s.updated {
		fail("", out.Meta.Coverage, model.NewError(model.ErrData, macro.ErrPeriod))
		return
	}
	for i, suffix := range []string{".latest", ".previous"} {
		a := start.AddDate(0, -i*width, 0)
		period := model.DateRange{Start: model.Date(a.Format(time.DateOnly)), End: model.Date(a.AddDate(0, width, -1).Format(time.DateOnly))}
		v := Observation{Series: id, Frequency: spec.frequency, Basis: macro.Current, Base: spec.base, Period: period, LatestLabel: row.label, Previous: i == 1, PageUpdated: s.updated}
		if spec.section == "depository" {
			v.Basis = macro.AtEnd
			v.Period.Start = v.Period.End
		}
		if id == M1 || id == M2 {
			// Edition 标记这一行的统计范围，页面更新日单独保留。
			edition := "nsdp-depository"
			if id == M1 {
				if period.End < "2025-01-01" {
					edition += "-m1-before-2025-unconfirmed"
				} else {
					edition += "-m1-from-2025"
				}
			}
			v.Money = &credit.Key{Region: "全国", Item: credit.Item(id), Kind: credit.Stock, Edition: edition}
		}
		meta := out.Meta
		meta.Coverage.Dates = &v.Period
		value, problem := spec.value(row.values[i])
		if problem != nil {
			fail(suffix, meta.Coverage, problem)
			continue
		}
		v.Value = value
		out.Records = append(out.Records, model.Record[Observation]{Value: v, Meta: &meta})
	}
}
