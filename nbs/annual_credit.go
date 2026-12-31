package nbs

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/macro/credit"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// AnnualPoint 指定全国年度统计公报中的年份、统计项目和金额或增速口径。
type AnnualPoint struct {
	Year int
	Item credit.Item
	Kind credit.Kind
}

// AnnualCreditQuery 在一次订阅中核对多个年份和项目。Latest 和 AsOf 二选一。
// 截点只按国家统计局发布公报的日期判断，不推断人民银行各月首发时刻。
type AnnualCreditQuery struct {
	Points []AnnualPoint
	Latest bool
	AsOf   time.Time
}

// AnnualCredit 是国家统计局年度统计公报明确给出的金融数据。ID 为原站公报编号。
// Value 同时保留来源与换算结果。金额从万亿元换算为元，百分值换算为小数比率。
type AnnualCredit struct {
	Key       credit.Key
	Frequency macro.Frequency
	Period    model.DateRange
	ID        string
	Published model.Publication
	Value     model.Conversion
}

func (p AnnualPoint) supported() bool {
	switch p.Item {
	case credit.M1, credit.M2, credit.RealEconomyRMB:
		return p.Kind == credit.Stock || p.Kind == credit.StockYoY
	case credit.SocialTotal:
		return p.Kind == credit.Stock || p.Kind == credit.StockYoY || p.Kind == credit.Cumulative
	case credit.BankLoans:
		return p.Kind == credit.Stock || p.Kind == credit.Cumulative
	}
	return false
}

var annualCredit = guanchao.NewEndpoint[AnnualCreditQuery, AnnualCredit]("macro.credit_annual", func(q AnnualCreditQuery) (guanchao.Scope, error) {
	if len(q.Points) == 0 || q.AsOf.IsZero() != q.Latest {
		return scope, model.ErrInvalidRequest
	}
	seen := make(map[AnnualPoint]bool, len(q.Points))
	for _, p := range q.Points {
		if p.Year < 1 || p.Year > 9999 || seen[p] {
			return scope, model.ErrInvalidRequest
		}
		if p.Kind == credit.Flow {
			return scope, model.NewError(model.ErrInvalidRequest, macro.ErrFrequency)
		}
		if !p.supported() {
			return scope, model.NewError(model.ErrInvalidRequest, macro.ErrUnknownSeries)
		}
		seen[p] = true
	}
	return scope, nil
})

// AnnualCreditEndpoint 查询国家统计局年度公报的 M1、M2、社会融资与人民币信贷。
func AnnualCreditEndpoint() *guanchao.Endpoint[AnnualCreditQuery, AnnualCredit] {
	ep := *annualCredit
	return &ep
}

var annualTitle = regexp.MustCompile(`^中华人民共和国([0-9]{4})年国民经济和社会发展统计公报$`)

func fetchAnnual(ctx context.Context, q AnnualCreditQuery, cursor string) (guanchao.Page[AnnualCredit], error) {
	var page guanchao.Page[AnnualCredit]
	out := &page.Result
	rows, err := readFeed(ctx, cursor, &out.Meta)
	if err != nil {
		return page, err
	}
	seen := make(map[string]*bulletin)
	years := make(map[int]*bulletin)
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return page, err
		}
		match := annualTitle.FindStringSubmatch(strings.TrimSpace(row.Title))
		if match == nil {
			continue
		}
		year, _ := strconv.Atoi(match[1])
		r, err := row.identify(Report{Period: period(match[1], 1, 12)}, zone)
		b := &bulletin{Report: r, err: err, body: strings.Join(strings.Fields(row.Content), "")}
		if b.err == nil && r.Published.Day < r.Period.End {
			b.err = model.ErrData
		}
		if b.duplicate(q.AsOf, seen) {
			continue
		}
		if prev := years[year]; prev != nil && !prev.hidden {
			if b.hidden {
				continue
			}
			if b.err == nil && prev.err == nil {
				b.err = model.ErrVersionConflict
			}
			if prev.err != nil {
				continue
			}
		}
		years[year] = b
	}
	out.Completeness = model.Complete
	for _, p := range q.Points {
		if err := ctx.Err(); err != nil {
			return page, err
		}
		dates := period(fmt.Sprintf("%04d", p.Year), 1, 12)
		if p.Kind != credit.Cumulative {
			dates.Start = dates.End
		}
		meta := out.Meta
		meta.Coverage.Dates = &dates
		v, problem := p.read(years[p.Year])
		if problem != nil {
			out.Failures = append(out.Failures, model.Failure{Object: string(p.Item) + "." + string(p.Kind), Coverage: meta.Coverage, Err: problem})
			out.Completeness = model.Partial
			continue
		}
		v.Period = dates
		out.Records = append(out.Records, model.Record[AnnualCredit]{Value: v, Meta: &meta})
	}
	if len(out.Records) == 0 {
		out.Completeness = model.Failed
	}
	return page, nil
}

// 同一报告年仅采用一份公报。年度公报之间没有可用于自动续接或相减的版本关系。
func (p AnnualPoint) read(b *bulletin) (AnnualCredit, *model.QueryError) {
	var out AnnualCredit
	if b == nil {
		return out, model.NewError(model.ErrNotCovered, macro.ErrPeriod)
	}
	if b.hidden {
		return out, model.NewError(model.ErrNotCovered, macro.ErrUnpublished)
	}
	if b.err != nil {
		kind := model.ErrData
		if k, ok := b.err.(model.ErrorKind); ok {
			kind = k
		}
		return out, model.NewError(kind, b.err)
	}
	x, problem := p.figure(b.body)
	if problem != nil {
		return out, problem
	}
	edition := fmt.Sprintf("nbs-annual-%04d", p.Year)
	if p.Item == credit.M1 {
		if p.Year < 2025 {
			edition += "-m1-before-2025"
		} else {
			edition += "-m1-from-2025"
		}
	}
	out.Key = credit.Key{Region: "全国", Item: p.Item, Kind: p.Kind, Edition: edition}
	out.ID, out.Frequency, out.Published, out.Value = b.ID, macro.Annual, b.Published, x
	return out, nil
}

const (
	footnote   = `(?:\[[0-9]+\])?`
	amount     = `([0-9]+(?:\.[0-9]+)?)万亿元`
	changeRate = `(增长|下降)([0-9]+(?:\.[0-9]+)?)%`
)

var (
	// 金融机构的人民币各项贷款与社融口径的实体经济人民币贷款各取自己的主语。
	yearTotals = map[credit.Item]*regexp.Regexp{
		credit.M1:             regexp.MustCompile(`(?:^|。)年末广义货币供应量（M2）[^。；]*；狭义货币供应量（M1）` + footnote + `余额` + amount + `(?:，` + changeRate + `)?`),
		credit.M2:             regexp.MustCompile(`(?:^|。)年末广义货币供应量（M2）余额` + amount + `(?:，比上年末` + changeRate + `)?`),
		credit.SocialTotal:    regexp.MustCompile(`(?:^|。)年末社会融资规模存量` + footnote + amount + `(?:，按可比口径计算，比上年末` + changeRate + `)?`),
		credit.RealEconomyRMB: regexp.MustCompile(`(?:^|。)年末社会融资规模存量[^。；]*，其中对实体经济发放的人民币贷款余额` + amount + `(?:，` + changeRate + `)?`),
		credit.BankLoans:      regexp.MustCompile(`(?:^|。)全部金融机构本外币各项贷款余额[^。；]*，其中人民币各项贷款余额` + amount + `(?:，(增加|减少)` + amount + `)?`),
	}
	financingFlow = regexp.MustCompile(`(?:^|。)全年社会融资规模增量` + footnote + amount)
)

func (p AnnualPoint) figure(body string) (model.Conversion, *model.QueryError) {
	var out model.Conversion
	field := yearTotals[p.Item]
	flow := p.Item == credit.SocialTotal && p.Kind == credit.Cumulative
	if flow {
		field = financingFlow
	}
	found := field.FindAllStringSubmatch(body, 2)
	if len(found) > 1 {
		return out, model.NewError(model.ErrData, guanchao.ErrKeyConflict)
	}
	if len(found) == 0 {
		return out, model.NewError(model.ErrParse, macro.ErrMissingValue)
	}
	m := found[0]
	n := m[1]
	if !flow && p.Kind != credit.Stock {
		if m[3] == "" {
			return out, model.NewError(model.ErrParse, macro.ErrMissingValue)
		}
		n = m[3]
		if m[2] == "下降" || m[2] == "减少" {
			n = "-" + n
		}
	}
	source, currency, target := model.UnitTrillion, model.CurrencyCNY, model.UnitCurrency
	if p.Kind == credit.StockYoY {
		source, currency, target = model.UnitPercent, "", model.UnitRatio
	}
	v, err := model.ParseValue(n, source, currency)
	if err != nil {
		return out, model.NewError(model.ErrParse, err)
	}
	out, err = v.Convert(target, nil)
	if err != nil {
		return out, model.NewError(model.ErrData, err)
	}
	return out, nil
}
