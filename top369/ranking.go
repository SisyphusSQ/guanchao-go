package top369

import (
	"context"
	"errors"
	"strings"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ranking"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/sector"
)

// FlowRankQuery 只比较一个上海业务日、一版分类的完整一层。
// 调用方须独立核准该版字典适用于当前板块产品，不用名称或今天的分类回填。
type FlowRankQuery struct {
	Key   sector.Key
	Day   model.Date
	Level int
	AsOf  time.Time
}

// FlowPosition 按档案顺序返回。Reported 为空表示缺报。两个名次仅为本地复算，
// 各自降序采用 1、1、3 竞争排名，0 表示没有足够证据。
// 截面中来源的显示顺序见 Reported.Row，来源没有发布数字名次或并列规则。
type FlowPosition struct {
	sector.Node
	Reported            *SectorFlow
	ChangeRank, NetRank int
}

// FlowRanking 保留成员档案的版本和范围。Unclassified 是该版字典无法定位的原报。
// Truncated 仅表示来源总数超过实收，不代表已查明未覆盖的具体原因。
type FlowRanking struct {
	sector.Header
	ArchiveSource string
	Day           model.Date
	Level         int
	AsOf          time.Time
	Boards        []FlowPosition
	Issues        []sector.Issue
	Unclassified  []SectorFlow
	Truncated     bool
}

// ErrFlowOrder 表示同一概念截面的相邻可比较行不符合净额降序。
var ErrFlowOrder = errors.New("top369: unexpected concept order")

// CompareSectorFlows 消费 IndustryFlowEndpoint 的各单日原报或 ConceptFlowEndpoint
// 的一次截面或若干单板块原报。不会联网、补查缺项、推断发布时间或修改原始结果。
// 调用方仍须处理原查询的 Failures 和错误，复算成功只说明所给层级与两列数值可比。
func CompareSectorFlows(ctx context.Context, d *sector.Directory, q FlowRankQuery, rows []SectorFlow) (FlowRanking, error) {
	if d == nil || q.Level < 1 || strings.TrimSpace(q.Key.Version) == "" || q.Key.Market != model.MarketCN {
		return FlowRanking{}, model.ErrInvalidRequest
	}
	system := System(q.Key.System)
	if codes[system] == nil || q.Key.Kind != sector.Industry && q.Key.Kind != sector.Concept ||
		(system == EMIndustry || system == THSIndustry) != (q.Key.Kind == sector.Industry) {
		return FlowRanking{}, model.ErrUnsupported
	}
	history, err := d.Members(ctx, sector.Query{Key: q.Key, Day: q.Day, AsOf: q.AsOf})
	if len(history.Records) == 0 {
		return FlowRanking{}, err
	}
	v := history.Records[0].Value
	out := FlowRanking{Header: v.Header, ArchiveSource: history.Meta.Source, Day: q.Day, Level: q.Level, AsOf: q.AsOf, Issues: v.Issues}
	levels := make(map[string]int, len(v.Nodes))
	for _, node := range v.Nodes {
		levels[node.Code] = node.Level
		if node.Level == q.Level {
			out.Boards = append(out.Boards, FlowPosition{Node: node})
		}
	}
	if len(out.Boards) == 0 {
		return out, model.ErrNotCovered
	}

	seen := make(map[string]SectorFlow, len(rows))
	var previous *model.Decimal
	var orderErr error
	earliest := q.AsOf
	for i, row := range rows {
		if e := ctx.Err(); e != nil {
			return FlowRanking{}, e
		}
		if e := q.checkRow(row, rows[0]); e != nil {
			return FlowRanking{}, e
		}
		if _, ok := seen[row.Code]; ok {
			return FlowRanking{}, gc.ErrKeyConflict
		}
		seen[row.Code] = row
		if row.Received.Time().Before(earliest) {
			earliest = row.Received.Time()
		}
		level, known := levels[row.Code]
		if !known {
			out.Unclassified = append(out.Unclassified, row)
		} else if row.Level != nil && *row.Level != level {
			return FlowRanking{}, model.ErrVersionConflict
		}
		if row.CrossSection {
			// 只接受一次截面，行号保留原始位置。跳号可以来自被解析器拒绝的行。
			if i > 0 && row.Row <= rows[i-1].Row {
				return FlowRanking{}, model.ErrProtocol
			}
			out.Truncated = row.Total > len(rows)
			if n := row.net(); n != nil && n.Number != nil {
				if previous != nil && previous.Cmp(*n.Number) < 0 {
					orderErr = ErrFlowOrder
				}
				previous = n.Number
			}
		} else if row.Total > 1 {
			out.Truncated = true
		}
	}
	// 同一业务日只需核对最早取得的那一行，按上海日界判断。
	if day, e := model.DateAt(earliest, "Asia/Shanghai"); len(rows) > 0 && (e != nil || day < q.Day) {
		return FlowRanking{}, model.ErrInvalidTime
	}
	coverageOK := err == nil && v.Complete && !out.Truncated && len(out.Unclassified) == 0
	for i := range out.Boards {
		p := &out.Boards[i]
		if row, ok := seen[p.Code]; ok {
			p.Reported = &row
		} else {
			coverageOK = false
		}
	}
	if !coverageOK {
		if out.Truncated {
			err = errors.Join(err, gc.ErrTruncated)
		}
		return out, errors.Join(model.ErrPartial, ErrFlowCoverage, orderErr, err)
	}
	changeOK := out.rank(false)
	netOK := out.rank(true)
	if !changeOK || !netOK {
		return out, errors.Join(model.ErrPartial, model.ErrNotCovered, orderErr)
	}
	if orderErr != nil {
		return out, errors.Join(model.ErrPartial, orderErr)
	}
	return out, nil
}

func (q FlowRankQuery) checkRow(r, first SectorFlow) error {
	key := q.Key
	key.Version = ""
	if r.Key != key || r.Day != q.Day || !codes[System(key.System)].MatchString(r.Code) || r.CrossSection != first.CrossSection {
		return model.ErrInvalidRequest
	}
	if r.Received.Time().IsZero() || r.Received.Time().After(q.AsOf) {
		return model.ErrTimeUncertain
	}
	if r.Row < 1 || r.Row > r.Total || !r.CrossSection && r.Row != 1 {
		return model.ErrProtocol
	}
	if r.CrossSection && (key.Kind != sector.Concept || first.Total != r.Total || !first.Received.Time().Equal(r.Received.Time())) {
		return model.ErrInvalidRequest
	}
	for _, v := range []*model.Value{r.ChangePercent, r.net()} {
		if v != nil && v.Validate() != nil {
			return model.ErrInvalidValue
		}
	}
	if n := r.net(); n != nil && (n.Unit != model.UnitCurrency || n.Currency != model.CurrencyCNY) {
		return model.ErrUnitMismatch
	}
	if r.ChangePercent != nil && r.ChangePercent.Unit != model.UnitPercent {
		return model.ErrUnitMismatch
	}
	return nil
}

func (r SectorFlow) net() *model.Value {
	if s := System(r.Key.System); s == EMConcept || s == EMIndustry {
		return r.Main.Net
	}
	return r.NetInflow
}

// 每列独立检查覆盖。不能在少数可用板块中重算“全层”名次。
func (r FlowRanking) rank(net bool) bool {
	entries := make([]ranking.Entry, 0, len(r.Boards))
	for i := range r.Boards {
		p := &r.Boards[i]
		v, rank := p.Reported.ChangePercent, &p.ChangeRank
		if net {
			v, rank = p.Reported.net(), &p.NetRank
		}
		if v == nil || v.Number == nil {
			return false
		}
		entries = append(entries, ranking.Entry{Score: v.Number.Rat(), Rank: rank})
	}
	ranking.Descending(entries)
	return true
}
