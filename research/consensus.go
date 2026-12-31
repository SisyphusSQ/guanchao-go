package research

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// Consensus 仅表示供应商直接发布的一项一致预期，Security 为已核实的稳定证券身份。
// Snapshot 是原报统计截面日，Window 是样本窗口，均不能代替 Origin.Published。
// Participants 仅记明示的参与者，不据此补写 SampleSize 或 SampleUnit。
type Consensus struct {
	Origin       content.Origin
	Market       model.Market
	Security     security.ID
	Estimate     Estimate
	Statistic    string
	Snapshot     model.Date `json:",omitempty"`
	Window       *model.DateRange
	SampleSize   *int
	SampleUnit   string
	Participants []Party
}

// ConsensusQuery 查同一证券、目标财年截至 AsOf 可见的所有原报版本。
// ID 非空时只取该渠道的指定版本，仍保留各个 EPS 口径和统计方法。
type ConsensusQuery struct {
	Market     model.Market
	Security   security.ID
	FiscalYear model.DateRange
	AsOf       time.Time
	ID         content.ID
}

func (q ConsensusQuery) describe() (guanchao.Scope, error) {
	c := model.Coverage{Market: q.Market, Dates: &q.FiscalYear}
	if c.Validate() != nil || strings.TrimSpace(string(q.Security)) == "" || q.AsOf.IsZero() || q.ID != (content.ID{}) && q.ID.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return guanchao.Scope{Market: q.Market, Asset: model.AssetStock, Granularity: "fiscal-year", Dates: &q.FiscalYear}, nil
}

func (c Consensus) validate() error {
	if err := c.Origin.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(string(c.Security)) == "" || c.SampleSize != nil && *c.SampleSize < 0 {
		return model.ErrData
	}
	if c.Snapshot != "" && c.Snapshot.Validate() != nil || c.Window != nil && c.Window.Validate() != nil {
		return model.ErrInvalidTime
	}
	return c.Estimate.validate()
}

func (c Consensus) clone() Consensus {
	c.Origin = c.Origin.Clone()
	c.Estimate.EPS = copyPrice(c.Estimate.EPS)
	if c.Window != nil {
		w := *c.Window
		c.Window = &w
	}
	if c.SampleSize != nil {
		n := *c.SampleSize
		c.SampleSize = &n
	}
	c.Participants = slices.Clone(c.Participants)
	return c
}

type subject struct {
	market model.Market
	id     security.ID
	year   model.DateRange
}

// ConsensusIndex 保存用户获权的一致预期原报。独立于单家机构研报。
type ConsensusIndex struct {
	source string
	rows   map[subject][]Consensus
}

// NewConsensusIndex 提交供应商原报。相同出处版本、证券、财年、币种、口径和统计方法下的冲突拒收。
func NewConsensusIndex(source string, rows []Consensus) (*ConsensusIndex, error) {
	if len(rows) == 0 || metadata(source, model.MarketCN, nil).Validate() != nil {
		return nil, model.ErrInvalidRequest
	}
	idx := &ConsensusIndex{source: source, rows: make(map[subject][]Consensus)}
	type key struct {
		ref       content.ID
		market    model.Market
		id        security.ID
		target    estimateKey
		statistic string
	}
	seen := make(map[key]Consensus)
	for i, c := range rows {
		if err := c.validate(); err != nil {
			return nil, fmt.Errorf("一致预期第 %d 行: %w", i+1, model.NewError(model.ErrData, err))
		}
		if metadata(source, c.Market, nil).Validate() != nil {
			return nil, model.ErrData
		}
		k := key{c.Origin.ID, c.Market, c.Security, c.Estimate.key(), c.Statistic}
		if old, ok := seen[k]; ok {
			if !reflect.DeepEqual(old, c) {
				return nil, model.NewError(model.ErrData, guanchao.ErrKeyConflict)
			}
			continue
		}
		seen[k] = c
		s := subject{c.Market, c.Security, c.Estimate.FiscalYear}
		idx.rows[s] = append(idx.rows[s], c.clone())
	}
	return idx, nil
}

// Lookup 按提交顺序保留所有可确认已发表的原报行，未公开的版本不进入结果。
// 统计窗口、参与范围或统计方法未知时仍保留原始缺项。
func (idx *ConsensusIndex) Lookup(ctx context.Context, q ConsensusQuery) (model.Result[Consensus], error) {
	var empty model.Result[Consensus]
	if _, err := q.describe(); err != nil {
		return empty, err
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	out := rawResult[Consensus](idx.source, q.Market, q.FiscalYear)
	for _, c := range idx.rows[subject{q.Market, q.Security, q.FiscalYear}] {
		if err := ctx.Err(); err != nil {
			return empty, err
		}
		if q.ID != (content.ID{}) && c.Origin.ID != q.ID {
			continue
		}
		if yes, err := c.Origin.VisibleAt(q.AsOf); !yes {
			if err != nil {
				out.Failures = append(out.Failures, model.Failure{Object: c.Origin.ID.Namespace, Coverage: out.Meta.Coverage, Err: model.NewError(model.ErrNotCovered, err)})
			}
			continue
		}
		out.Records = append(out.Records, model.Record[Consensus]{Value: c.clone()})
	}
	return resultOf(out)
}
