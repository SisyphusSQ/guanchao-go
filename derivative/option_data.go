package derivative

import (
	"cmp"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// OptionTotals 按来源保留成交量、成交金额和持仓。数量按手或合约张数，不套用标的的交易单位。
// VolumeBasis 同时说明量额的单边或双边统计，PositionBasis 独立说明持仓。
type OptionTotals struct {
	Volume, Amount, OpenInterest *model.Value
	VolumeBasis, PositionBasis   Counting
}

// OptionReference 绑定一日、一份具体合约及其当日有效规则。PriceUnit 须与规则一致。
// Reference 标记来源记录的可公开编号。
type OptionReference struct {
	Key         Key
	Date        model.Date
	RuleVersion string
	PriceUnit   string
	Reference   string
}

// ReportedMeasure 保留供应商原数和原单位。Number 为空表示缺数，Unit 为空表示来源未说明口径。
type ReportedMeasure struct {
	Number *model.Decimal
	Unit   string
}

// ReportedRisk 只存来源披露的模型与数值，时点和出处沿用所属报价或日表。
// Model 可留空，未披露的参数、年化口径及敏感度单位保持未知。
type ReportedRisk struct {
	Model            string
	TheoreticalPrice ReportedMeasure
	IV               ReportedMeasure
	Delta            ReportedMeasure
	Gamma            ReportedMeasure
	Theta            ReportedMeasure
	Vega             ReportedMeasure
}

func (r *ReportedRisk) clone() *ReportedRisk {
	if r == nil {
		return nil
	}
	v := *r
	for _, m := range []*ReportedMeasure{&v.TheoreticalPrice, &v.IV, &v.Delta, &v.Gamma, &v.Theta, &v.Vega} {
		m.Number = copyPointer(m.Number)
	}
	return &v
}

// OptionLevel 是实际档位，Number 从 1 开始。Price 缺失时该档仍算缺价，Quantity 可独立缺失。
type OptionLevel struct {
	Number   int
	Price    *model.Decimal
	Quantity *model.Value
}

// OptionQuote 只保存盘中原始观察，不跨时刻补档。At 是报价时刻，Available 是本版可用时刻。
// 报价和行权价按对应 Rule 的 PriceUnit 理解。Last 未披露时为空。
type OptionQuote struct {
	OptionReference
	At, Available model.Instant
	Bids, Asks    []OptionLevel
	Last          *model.Decimal
	Totals        OptionTotals
	Reported      *ReportedRisk `json:",omitempty"` // 仅本版快照随附的模型字段。
}

// OptionDaily 记录合约级日表。收盘、结算和日终统计分别保留，不能用盘中最新价补齐。
type OptionDaily struct {
	OptionReference
	Published         model.Publication
	Close, Settlement *model.Decimal
	Totals            OptionTotals
	Reported          *ReportedRisk `json:",omitempty"` // 仅本版日表随附的模型字段。
}

// OptionSummary 是整系列的统计，不能分派到合约或某一侧。
type OptionSummary struct {
	Series    OptionSeries
	Date      model.Date
	Reference string
	Published model.Publication
	Totals    OptionTotals
}

// OptionData 接受用户有权使用的结构化记录。若只提供选定范围的一部分，须注明 Excerpt。
type OptionData struct {
	Quotes    []OptionQuote
	Dailies   []OptionDaily
	Summaries []OptionSummary
	Excerpt   bool
}

type optionKey struct {
	key  Key
	date model.Date
}

// Options 保存只读的快照、日表与系列统计。各来源分别构造实例。
type Options struct {
	source    string
	catalog   *Catalog
	quotes    map[optionKey][]OptionQuote
	dailies   map[optionKey][]OptionDaily
	summaries map[model.Date][]OptionSummary
	excerpt   bool
}

func optionQuantity(v *model.Value) error {
	if v == nil {
		return nil
	}
	if err := v.Validate(); err != nil {
		return err
	}
	if v.Unit != model.UnitLot && v.Unit != model.UnitContract {
		return model.ErrUnitMismatch
	}
	if v.Number != nil && (v.Number.Sign() < 0 || !v.Number.Rat().IsInt()) {
		return model.ErrInvalidValue
	}
	return nil
}

func (t OptionTotals) validate() error {
	if !t.VolumeBasis.valid() || !t.PositionBasis.valid() {
		return model.ErrInvalidRequest
	}
	if err := optionQuantity(t.Volume); err != nil {
		return err
	}
	if err := optionQuantity(t.OpenInterest); err != nil {
		return err
	}
	if v := t.Amount; v != nil {
		if err := v.Validate(); err != nil {
			return err
		}
		if v.Currency != model.CurrencyCNY {
			return model.ErrUnitMismatch
		}
		if v.Number != nil && v.Number.Sign() < 0 {
			return model.ErrInvalidValue
		}
	}
	return nil
}

func (t OptionTotals) missingBasis() bool {
	return t.VolumeBasis == "" && (t.Volume != nil && t.Volume.Number != nil || t.Amount != nil && t.Amount.Number != nil) ||
		t.PositionBasis == "" && t.OpenInterest != nil && t.OpenInterest.Number != nil
}

func copyOptionValue(v *model.Value) *model.Value {
	if v == nil {
		return nil
	}
	c := *v
	c.Number = copyPointer(c.Number)
	return &c
}

func (t OptionTotals) clone() OptionTotals {
	t.Volume = copyOptionValue(t.Volume)
	t.Amount = copyOptionValue(t.Amount)
	t.OpenInterest = copyOptionValue(t.OpenInterest)
	return t
}

func cloneLevels(levels []OptionLevel) []OptionLevel {
	out := slices.Clone(levels)
	for i, v := range out {
		out[i].Price = copyPointer(v.Price)
		out[i].Quantity = copyOptionValue(v.Quantity)
	}
	return out
}

func (q OptionQuote) clone() OptionQuote {
	q.Last = copyPointer(q.Last)
	q.Bids, q.Asks = cloneLevels(q.Bids), cloneLevels(q.Asks)
	q.Totals = q.Totals.clone()
	q.Reported = q.Reported.clone()
	return q
}

func (d OptionDaily) clone() OptionDaily {
	d.Published = clonePublication(d.Published)
	d.Close, d.Settlement = copyPointer(d.Close), copyPointer(d.Settlement)
	d.Totals = d.Totals.clone()
	d.Reported = d.Reported.clone()
	return d
}

func (s OptionSummary) clone() OptionSummary {
	s.Series.Target = s.Series.Target.clone()
	s.Published = clonePublication(s.Published)
	s.Totals = s.Totals.clone()
	return s
}

// 只按原档号排序。即使一档缺失，也不得将二档前移。
func prepareLevels(rows []OptionLevel) error {
	slices.SortFunc(rows, func(a, b OptionLevel) int { return cmp.Compare(a.Number, b.Number) })
	for i, l := range rows {
		if l.Number < 1 || l.Price != nil && l.Price.Sign() < 0 {
			return model.ErrInvalidValue
		}
		if i > 0 && l.Number == rows[i-1].Number {
			return model.ErrVersionConflict
		}
		if err := optionQuantity(l.Quantity); err != nil {
			return err
		}
	}
	return nil
}

func (r OptionReference) validate(c *Catalog) error {
	if r.Key.ID.Asset != model.AssetOption || r.Key.Kind != Listed || r.Date.Validate() != nil ||
		strings.TrimSpace(r.Reference) == "" || strings.TrimSpace(r.RuleVersion) == "" || strings.TrimSpace(r.PriceUnit) == "" {
		return model.ErrInvalidRequest
	}
	if _, ok := c.contracts[r.Key]; !ok {
		return model.ErrCodeNotFound
	}
	return nil
}

func (r OptionReference) checkRule(rule *Rule) error {
	if r.RuleVersion != rule.Version {
		return ErrOptionTerms
	}
	if r.PriceUnit != rule.PriceUnit {
		return model.ErrUnitMismatch
	}
	return nil
}

func (q OptionQuote) prepare(c *Catalog) error {
	if err := q.OptionReference.validate(c); err != nil {
		return err
	}
	if q.At.String() == "" || q.Available.String() == "" || q.Available.Time().Before(q.At.Time()) {
		return model.ErrInvalidTime
	}
	if q.Last != nil && q.Last.Sign() < 0 {
		return model.ErrInvalidValue
	}
	if err := prepareLevels(q.Bids); err != nil {
		return err
	}
	if err := prepareLevels(q.Asks); err != nil {
		return err
	}
	return q.Totals.validate()
}

func (d OptionDaily) validate(c *Catalog) error {
	if err := d.OptionReference.validate(c); err != nil {
		return err
	}
	if d.Close != nil && d.Close.Sign() < 0 || d.Settlement != nil && d.Settlement.Sign() < 0 {
		return model.ErrInvalidValue
	}
	return d.Totals.validate()
}

func compareOptionTime(a, b OptionQuote) int {
	return cmp.Or(b.At.Time().Compare(a.At.Time()), b.Available.Time().Compare(a.Available.Time()))
}

// NewOptions 将调用方的原始记录绑定到已有目录，不从简称拆解规格，也不启用交易所网络访问。
func NewOptions(source string, catalog *Catalog, data OptionData) (*Options, error) {
	meta := model.Provenance{Source: source, Method: model.MethodCustom, Origin: model.OriginRaw, Precision: model.PrecisionDate, Coverage: model.Coverage{Market: model.MarketCN}}
	if catalog == nil || meta.Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	if err := checkLocalSource(source); err != nil {
		return nil, err
	}
	b := &Options{source: source, catalog: catalog, quotes: make(map[optionKey][]OptionQuote), dailies: make(map[optionKey][]OptionDaily),
		summaries: make(map[model.Date][]OptionSummary), excerpt: data.Excerpt}
	for _, input := range data.Quotes {
		q := input.clone()
		if err := q.prepare(catalog); err != nil {
			return nil, &ContractError{Key: q.Key, Date: q.Date, Err: err}
		}
		k := optionKey{q.Key, q.Date}
		b.quotes[k] = append(b.quotes[k], q)
	}
	for _, rows := range b.quotes {
		slices.SortFunc(rows, compareOptionTime)
	}
	for _, d := range data.Dailies {
		if err := d.validate(catalog); err != nil {
			return nil, &ContractError{Key: d.Key, Date: d.Date, Err: err}
		}
		k := optionKey{d.Key, d.Date}
		if !slices.ContainsFunc(b.dailies[k], func(v OptionDaily) bool { return reflect.DeepEqual(v, d) }) {
			b.dailies[k] = append(b.dailies[k], d.clone())
		}
	}
	for _, s := range data.Summaries {
		if !s.Series.valid() || s.Date.Validate() != nil || s.Date > s.Series.Expiry || strings.TrimSpace(s.Reference) == "" ||
			s.Totals.Volume == nil && s.Totals.Amount == nil && s.Totals.OpenInterest == nil {
			return nil, model.ErrInvalidRequest
		}
		if err := s.Totals.validate(); err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(b.summaries[s.Date], func(v OptionSummary) bool { return reflect.DeepEqual(v, s) }) {
			b.summaries[s.Date] = append(b.summaries[s.Date], s.clone())
		}
	}
	return b, nil
}

func latestOptionVersion[T any](rows []T, date model.Date, asOf time.Time, get func(T) model.Publication) (*T, error) {
	times := make([]model.VersionTimes, len(rows))
	for i, row := range rows {
		times[i] = model.VersionTimes{Effective: date, Published: get(row)}
	}
	i, err := model.LatestKnown(times, asOf)
	if err != nil || i < 0 {
		return nil, err
	}
	release, err := times[i].Published.DatesIn("Asia/Shanghai")
	if err != nil {
		return nil, err
	}
	if release.Start < date {
		return nil, model.ErrInvalidTime
	}
	return &rows[i], nil
}
