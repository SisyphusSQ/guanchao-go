package research

import (
	"context"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/content"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/security"
)

// MeanQuery 指定参与复算的唯一目录、证券、发布日闭区间、可知时点和可比口径。
// RatingSystem 与 Basis 只做精确匹配，不从评级词、标题或金额反推。
type MeanQuery struct {
	Catalog      Catalog
	Security     security.ID
	Dates        model.DateRange
	AsOf         time.Time
	FiscalYear   model.DateRange
	Basis        string
	Currency     model.Currency
	RatingSystem string
	Scale        int
	Rounding     model.Rounding
}

// LocalMean 是按机构等权复算的 EPS 算术均值。Selected 每家一行，按机构编号排列，
// 只含目标口径。Count 只计有数的机构，缺值行保留以便核对。Count 为零时 EPS 为 nil。
type LocalMean struct {
	Query    MeanQuery
	Meta     model.Provenance
	Selected []ForecastItem
	Count    int
	EPS      *model.Value
}

// MeanEPS 先筛可见样本，再选每家机构最近一版，最后排除缺数并只在输出时舍入。
// 不根据分析师人数加权，也不把某家机构的预测登记为供应商一致预期。
func (f *Forecasts) MeanEPS(ctx context.Context, q MeanQuery) (LocalMean, error) {
	if q.Currency.Validate() != nil || strings.TrimSpace(q.Basis) == "" || strings.TrimSpace(q.RatingSystem) == "" ||
		q.Scale < 0 || q.Scale > model.MaxDecimalScale || q.Rounding > model.RoundTowardZero {
		return LocalMean{}, model.ErrInvalidRequest
	}
	filter := ForecastQuery{Reports: Query{Catalog: q.Catalog, Security: q.Security, Dates: q.Dates, AsOf: q.AsOf}, FiscalYear: &q.FiscalYear}
	rows, err := f.lookup(ctx, filter, &q)
	if err != nil {
		return LocalMean{}, err
	}
	firms := make(map[string][]ForecastItem)
	var ids []string
	for _, r := range rows.Records {
		id := r.Value.Metadata.Institution.ID
		if strings.TrimSpace(id) == "" {
			return LocalMean{}, model.ErrNotCovered
		}
		if len(firms[id]) == 0 {
			ids = append(ids, id)
		}
		firms[id] = append(firms[id], r.Value)
	}
	slices.Sort(ids)
	out := LocalMean{Query: q, Meta: rows.Meta}
	out.Meta.Method, out.Meta.Origin = model.MethodCompute, model.OriginDerived
	sum := new(big.Rat)
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return LocalMean{}, err
		}
		item, err := f.index.latestForecast(ctx, q, firms[id])
		if err != nil {
			return LocalMean{}, err
		}
		out.Selected = append(out.Selected, item)
		if n := item.Estimates[0].EPS.Number; n != nil {
			sum.Add(sum, n.Rat())
			out.Count++
		}
	}
	if out.Count > 0 {
		mean := sum.Quo(sum, big.NewRat(int64(out.Count), 1))
		n, err := model.FromRat(mean, q.Scale, q.Rounding)
		if err != nil {
			return LocalMean{}, err
		}
		out.EPS = &model.Value{Number: &n, Unit: model.UnitCurrency, Currency: q.Currency}
	}
	return out, nil
}

// 从同口径候选向前追溯。中间版可以只涉及其他财年，仅用它证明版本关系。
func (idx *Index) latestForecast(ctx context.Context, q MeanQuery, rows []ForecastItem) (ForecastItem, error) {
	if len(rows) == 1 {
		return rows[0], nil
	}
	replaced := make(map[content.ID]bool)
	for _, row := range rows {
		ref := row.Report
		ref.ID = row.Metadata.Previous
		for ref.ID != (content.ID{}) && !replaced[ref.ID] {
			// 未公开的报告取不到身份。其他股票缺映射时仍可采信本证券的明确关联。
			prev, _ := idx.Resolve(ctx, ref, q.AsOf)
			if err := ctx.Err(); err != nil {
				return ForecastItem{}, err
			}
			if prev.Institution.ID != row.Metadata.Institution.ID || !q.Dates.Contains(prev.Day) || !slices.Contains(prev.Securities, q.Security) {
				break
			}
			replaced[ref.ID] = true
			ref.ID = prev.Previous
		}
	}
	var times []model.VersionTimes
	var indices []int
	for i, r := range rows {
		if !replaced[r.Report.ID] {
			times = append(times, model.VersionTimes{Published: r.Metadata.Origin.Published})
			indices = append(indices, i)
		}
	}
	best, err := model.LatestPublished(times)
	if err != nil {
		return ForecastItem{}, model.NewError(model.ErrData, err)
	}
	return rows[indices[best]], nil
}
