// Package adjust 以可追溯的股票原价和指定基准日计算前后复权价格。
package adjust

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Convention 表示来源累计因子与原价的关系。未识别的关系只可查询原值。
type Convention string

const (
	Multiply Convention = "multiply" // 统一口径价格等于原价乘因子。
	Divide   Convention = "divide"   // 统一口径价格等于原价除以因子。
)

// Factor 保存单一来源的逐日累计因子。Definition 说明算法及现金、送配口径，
// Basis 标识该序列共同的归一基准，Reference 记录来源证据。没有定义时保留空值。
// Published 必须是该日该版本确实可用的时间，不能以因子对应日期代填。
type Factor struct {
	ID         model.InstrumentID
	Date       model.Date
	Value      model.Value
	Convention Convention
	Definition string
	Basis      string
	Version    string
	Published  model.Publication
	Reference  string
}

// FactorQuery 查询闭区间内截至 AsOf 最新可见的来源因子，不补缺日。
type FactorQuery struct {
	ID    model.InstrumentID
	Dates model.DateRange
	AsOf  time.Time
}

// FactorBook 保存自有来源因子，按证券、日期和披露版本查询。
type FactorBook struct {
	source string
	rows   map[model.InstrumentID]map[model.Date][]Factor
}

var (
	// ErrFactorConflict 表示同版不同值或同日多个版本无法确定先后。
	ErrFactorConflict = errors.New("ambiguous factor versions")
	// ErrFactorBasis 表示因子定义、版本或归一基准未知或不一致。
	ErrFactorBasis = errors.New("incompatible or unknown factor basis")
	// ErrMissingFactor 表示缺少某个报价日、除权日或基准日的必要因子。
	ErrMissingFactor = errors.New("missing adjustment factor")
)

func (f Factor) clone() Factor {
	f.Value.Number = copyOf(f.Value.Number)
	f.Published.At = copyOf(f.Published.At)
	return f
}

// NewFactorBook 复制调用方的可用因子资料，不发起网络访问。
// 非正、缺数和未说明算法的原值仍可查验，不能参与复权。
func NewFactorBook(source string, rows []Factor) (*FactorBook, error) {
	if len(rows) == 0 {
		return nil, model.ErrInvalidRequest
	}
	b := &FactorBook{source: source, rows: make(map[model.InstrumentID]map[model.Date][]Factor)}
	if err := b.meta(rows[0].ID, nil).Validate(); err != nil {
		return nil, model.NewError(model.ErrInvalidRequest, err)
	}
	for _, f := range rows {
		if err := validateID(f.ID); err != nil {
			return nil, err
		}
		if f.Date.Validate() != nil || strings.TrimSpace(f.Reference) == "" {
			return nil, model.ErrInvalidRequest
		}
		if err := f.Value.Validate(); err != nil {
			return nil, model.NewError(model.ErrInvalidRequest, err)
		}
		if b.rows[f.ID] == nil {
			b.rows[f.ID] = make(map[model.Date][]Factor)
		}
		b.rows[f.ID][f.Date] = append(b.rows[f.ID][f.Date], f.clone())
	}
	return b, nil
}

func (b *FactorBook) meta(id model.InstrumentID, dates *model.DateRange) model.Provenance {
	return model.Provenance{Source: b.source, Method: model.MethodCustom, Origin: model.OriginRaw,
		Precision: model.PrecisionDate, Coverage: model.Coverage{Market: id.Market, Dates: dates}}
}

func latest(rows []Factor, asOf time.Time) (*Factor, error) {
	seen := make(map[string]Factor)
	var versions []model.VersionTimes
	var visible []Factor
	for _, f := range rows {
		ok, err := f.Published.VisibleAt(asOf)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if prev, ok := seen[f.Version]; ok {
			if !reflect.DeepEqual(f, prev) {
				return nil, ErrFactorConflict
			}
			continue
		}
		seen[f.Version] = f
		visible = append(visible, f)
		versions = append(versions, model.VersionTimes{Published: f.Published})
	}
	i, err := model.LatestPublished(versions)
	if err != nil {
		return nil, errors.Join(ErrFactorConflict, err)
	}
	if i < 0 {
		return nil, nil
	}
	return &visible[i], nil
}

// Factors 只返回可确定版本的来源原值。冲突或披露时间不明会列出该日失败。
// 未提供报价日集合，因此完整空集只说明资料内无匹配项。
func (b *FactorBook) Factors(ctx context.Context, q FactorQuery) (model.Result[Factor], error) {
	var out model.Result[Factor]
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if _, err := q.scope(); err != nil {
		return out, err
	}
	out.Meta = b.meta(q.ID, &q.Dates)
	byDate := b.rows[q.ID]
	if len(byDate) == 0 {
		out.Completeness = model.NotCovered
		return out, out.Err()
	}
	through, err := model.DateAt(q.AsOf, "Asia/Shanghai")
	if err != nil {
		return model.Result[Factor]{}, err
	}
	for _, day := range slices.Sorted(maps.Keys(byDate)) {
		if err := ctx.Err(); err != nil {
			return model.Result[Factor]{}, err
		}
		if day > through || !q.Dates.Contains(day) {
			continue
		}
		f, err := latest(byDate[day], q.AsOf)
		if err != nil {
			fail(&out, q.ID, single(day), "factor", err)
			continue
		}
		if f != nil {
			out.Records = append(out.Records, model.Record[Factor]{Value: f.clone()})
		}
	}
	return finish(out)
}

func (q FactorQuery) scope() (guanchao.Scope, error) {
	if q.AsOf.IsZero() || q.Dates.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return guanchao.Scope{Market: q.ID.Market, Venue: q.ID.Venue, Asset: q.ID.Asset, Granularity: "day", Dates: &q.Dates}, validateID(q.ID)
}

var factorEndpoint = guanchao.NewEndpoint[FactorQuery, Factor]("stock.factor", FactorQuery.scope)

// FactorEndpoint 返回查询来源原始因子的端点。
func FactorEndpoint() *guanchao.Endpoint[FactorQuery, Factor] { ep := *factorEndpoint; return &ep }

// Register 为账簿内有资料的交易场所注册本地因子查询。
func (b *FactorBook) Register(c *guanchao.Client) error {
	return b.RegisterFor(c, guanchao.Local)
}

// RegisterFor 指定自备因子可用的环境，原价与公司行为的许可需另核。
func (b *FactorBook) RegisterFor(c *guanchao.Client, env guanchao.Environment) error {
	if b == nil {
		return model.ErrInvalidRequest
	}
	venues := make(map[model.Venue]guanchao.Scope)
	for id := range b.rows {
		venues[id.Venue] = guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: "day"}
	}
	return guanchao.RegisterFor(c, FactorEndpoint(), b.source, model.MethodCustom, slices.Collect(maps.Values(venues)), b, env)
}

// FetchPage 供统一客户端读取本地因子，不接受外部游标。
func (b *FactorBook) FetchPage(ctx context.Context, q FactorQuery, cursor string) (guanchao.Page[Factor], error) {
	if cursor != "" {
		return guanchao.Page[Factor]{}, guanchao.ErrCursor
	}
	r, err := b.Factors(ctx, q)
	if r.Completeness != "" {
		err = nil
	}
	return guanchao.Page[Factor]{Result: r}, err
}
