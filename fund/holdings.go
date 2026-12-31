package fund

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ReportKind 区分同一截止日的不同定期资料。
type ReportKind string

const (
	Quarterly ReportKind = "quarter"
	Interim   ReportKind = "interim"
	Annual    ReportKind = "annual"
)

// Disclosure 表示来源明示的持仓范围。仅 FullPortfolio 可用于表达完整组合。
type Disclosure string

const (
	TopTen          Disclosure = "top_ten"
	FullPortfolio   Disclosure = "full"
	OtherDisclosure Disclosure = "other"
)

// HoldingCode 按同一来源的市场标签与原码联合定位。原码不去前导零、后缀或大小写。
type HoldingCode struct {
	Market string
	Code   string
}

// Holding 保存披露的原始排名及数值，不按取得顺序、币种或现价重新排序。
type Holding struct {
	Rank        int
	Raw         HoldingCode
	Name        string
	Instrument  *model.InstrumentID `json:",omitempty"`
	Quantity    model.Value
	MarketValue model.Value
	Weight      model.Value // 占基金资产净值比率，保留原始比例或百分单位。
}

// HoldingReport 是一次完整版本输入。Share 留空表示产品层，Covers 列出可见依据中适用的份额。
// RowsComplete 仅表示所声明范围已全部录入。前十大即使全部录入也不代表完整组合。
type HoldingReport struct {
	Market       model.Market
	Product      ProductID
	Share        ShareID
	Covers       []ShareID
	Kind         ReportKind
	Period       model.DateRange
	Effective    model.Date // 持仓所属日，留空采用报告期末。
	Version      string
	Reference    string
	Published    model.Publication
	Revised      *model.Publication `json:",omitempty"`
	Scope        Disclosure
	Description  string
	RowsComplete bool
	Positions    []Holding
}

func cloneNumber(v model.Value) model.Value {
	if v.Number != nil {
		n := *v.Number
		v.Number = &n
	}
	return v
}

func (r HoldingReport) clone() HoldingReport {
	r.Published = clonePublication(r.Published)
	if r.Revised != nil {
		rev := clonePublication(*r.Revised)
		r.Revised = &rev
	}
	r.Covers = slices.Clone(r.Covers)
	r.Positions = slices.Clone(r.Positions)
	for i, h := range r.Positions {
		if h.Instrument != nil {
			id := *h.Instrument
			h.Instrument = &id
		}
		h.Quantity, h.MarketValue, h.Weight = cloneNumber(h.Quantity), cloneNumber(h.MarketValue), cloneNumber(h.Weight)
		r.Positions[i] = h
	}
	return r
}

// WithMappings 用适用于本版报告的原始市场与代码对照表补全标识，返回新副本。
// 未命中或缺少市场时保留原记录。与已经确认的标识冲突时拒绝覆盖。
func (r HoldingReport) WithMappings(codes map[HoldingCode]model.InstrumentID) (HoldingReport, error) {
	result := r.clone()
	for i, h := range result.Positions {
		if strings.TrimSpace(h.Raw.Market) == "" || strings.TrimSpace(h.Raw.Code) == "" {
			continue
		}
		id, ok := codes[h.Raw]
		if !ok {
			continue
		}
		if id.Validate() != nil || h.Instrument != nil && *h.Instrument != id {
			return HoldingReport{}, fmt.Errorf("position %d: %w", i+1, model.ErrData)
		}
		result.Positions[i].Instrument = &id
	}
	return result, nil
}

type holdingKey struct {
	market  model.Market
	product ProductID
	share   ShareID
	period  model.DateRange
	kind    ReportKind
}

// Holdings 按产品或单项份额分别保存用户提供的完整报告版本。
type Holdings struct {
	source string
	data   map[holdingKey][]HoldingReport
}

func (h *Holdings) meta(m model.Market, period model.DateRange) model.Provenance {
	return model.Provenance{Source: h.source, Method: model.MethodCustom, Origin: model.OriginRaw, Precision: model.PrecisionDate,
		Coverage: model.Coverage{Market: m, Dates: &period}}
}

// NewHoldings 建立只读持仓索引。重复取得同一版相同资料只保存一次。
func NewHoldings(source string, reports []HoldingReport) (*Holdings, error) {
	if len(reports) == 0 {
		return nil, model.ErrInvalidRequest
	}
	h := &Holdings{source: source, data: make(map[holdingKey][]HoldingReport)}
	if err := h.meta(reports[0].Market, reports[0].Period).Validate(); err != nil {
		return nil, model.NewError(model.ErrInvalidRequest, err)
	}
	for i, r := range reports {
		if r.Effective == "" {
			r.Effective = r.Period.End
		}
		if err := r.validate(); err != nil {
			return nil, fmt.Errorf("report %d: %w", i+1, err)
		}
		key := holdingKey{r.Market, r.Product, r.Share, r.Period, r.Kind}
		versions := h.data[key]
		// 同一产品报告可能从多个份额入口重复取得。仅在其余内容完全相同时并集适用份额。
		index := slices.IndexFunc(versions, func(v HoldingReport) bool {
			other := r
			v.Covers, other.Covers = nil, nil
			return reflect.DeepEqual(v, other)
		})
		if index < 0 {
			h.data[key] = append(versions, r.clone())
			continue
		}
		for _, id := range r.Covers {
			if !slices.Contains(versions[index].Covers, id) {
				versions[index].Covers = append(versions[index].Covers, id)
			}
		}
	}
	return h, nil
}

func (k ReportKind) valid() bool { return k == Quarterly || k == Interim || k == Annual }

func (r HoldingReport) validate() error {
	if (model.Coverage{Market: r.Market, Dates: &r.Period}).Validate() != nil || strings.TrimSpace(string(r.Product)) == "" || !r.Kind.valid() ||
		r.Effective.Validate() != nil || !r.Period.Contains(r.Effective) || strings.TrimSpace(r.Version) == "" {
		return model.ErrData
	}
	if r.Share != "" && (strings.TrimSpace(string(r.Share)) == "" || len(r.Covers) > 0) {
		return model.ErrData
	}
	for _, id := range r.Covers {
		if strings.TrimSpace(string(id)) == "" {
			return model.ErrData
		}
	}
	switch r.Scope {
	case FullPortfolio, TopTen:
	case OtherDisclosure:
		if strings.TrimSpace(r.Description) == "" {
			return model.ErrData
		}
	default:
		return model.ErrData
	}
	for i, h := range r.Positions {
		if h.Rank < 1 || r.Scope == TopTen && h.Rank > 10 || !h.valid() {
			return fmt.Errorf("position %d: %w", i+1, model.ErrData)
		}
	}
	return nil
}

func (h Holding) valid() bool {
	if h.Instrument != nil && (strings.TrimSpace(h.Raw.Code) == "" || strings.TrimSpace(h.Raw.Market) == "" || h.Instrument.Validate() != nil) {
		return false
	}
	if h.Quantity.Validate() != nil || h.MarketValue.Validate() != nil || h.Weight.Validate() != nil {
		return false
	}
	switch h.Quantity.Unit {
	case model.UnitShare, model.UnitFundShare, model.UnitPiece:
	default:
		return false
	}
	switch h.MarketValue.Unit {
	case model.UnitCurrency, model.UnitCent, model.UnitTenThousand:
	default:
		return false
	}
	return h.Weight.Unit == model.UnitPercent || h.Weight.Unit == model.UnitRatio
}
