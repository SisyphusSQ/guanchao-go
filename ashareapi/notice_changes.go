package ashareapi

import (
	"fmt"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// NoticeList 将一次 StockNoticeEndpoint 查询的原始参数与整批结果配对。
// 获准留存时须一同保存。目录中的 Total 只对应这次列表，不代表全部历史披露。
type NoticeList struct {
	Query  StockNoticeQuery
	Result model.Result[NoticeItem]
}

// NoticeChange 保留目录中首次见到的编号或同号变化前后的原报。
// Previous 为空只表示前次未见。两次 Received 是取得时刻，不能据此判定正式动作或发生时间。
type NoticeChange struct {
	Previous *NoticeItem `json:",omitempty"`
	Current  NoticeItem
}

func noticeFields(v NoticeItem) noticeRow {
	return noticeRow{ID: v.ID, Symbol: v.Symbol, Type: v.Type, Title: v.Title, NewsType: v.NewsType,
		Time: v.RawTime, Update: v.RawUpdateTime}
}

func noticeListMeta(p model.Provenance) bool {
	return p.Source == Source && p.Method == model.MethodOnline && p.Origin == model.OriginRaw &&
		p.Coverage == (model.Coverage{Market: model.MarketCN}) && p.Collected != nil
}

// 核对原页位置，避免将少页、挑选过的对象或不同渠道拼成一轮完整观测。
func (w NoticeList) byID() (map[string]int, error) {
	q, r := w.Query, w.Result
	if err := r.Err(); err != nil {
		return nil, err
	}
	if !ashare.InSHSZRange(q.Stock) || q.Limit < 1 || q.Limit > 100 || q.MaxPages < 1 {
		return nil, model.ErrInvalidRequest
	}
	if q.Offset != 0 || q.Dates != nil || len(r.Records) == 0 || (len(r.Records)-1)/q.Limit >= q.MaxPages {
		return nil, model.NewError(model.ErrNotCovered, guanchao.ErrTruncated)
	}
	if !noticeListMeta(r.Meta) {
		return nil, model.ErrInvalidResult
	}
	symbol := stockCode(q.Stock)
	index := make(map[string]int, len(r.Records))
	for i, row := range r.Records {
		v := row.Value
		if v.Stock != q.Stock || !noticeFields(v).matches(symbol, q.Type) || !label.MatchString(v.Upstream) {
			return nil, model.ErrInvalidResult
		}
		if v.Total == nil || *v.Total != len(r.Records) || v.Offset != i/q.Limit*q.Limit || v.Row != i%q.Limit+1 {
			return nil, model.NewError(model.ErrNotCovered, guanchao.ErrTruncated)
		}
		if v.Upstream != r.Records[0].Value.Upstream {
			return nil, guanchao.ErrSnapshotChanged
		}
		if v.limited() {
			return nil, model.ErrRateLimited
		}
		if v.ServiceStale || v.Degraded {
			return nil, model.ErrNotCovered
		}
		if row.Meta == nil || !noticeListMeta(*row.Meta) || !row.Meta.Collected.Time().Equal(v.Received.Time()) {
			return nil, model.ErrInvalidResult
		}
		if i > 0 && v.Received.Time().Before(r.Records[i-1].Value.Received.Time()) {
			return nil, model.ErrInvalidTime
		}
		if _, exists := index[v.ID]; exists {
			return nil, guanchao.ErrKeyConflict
		}
		index[v.ID] = i
	}
	if !r.Meta.Collected.Time().Equal(r.Records[len(r.Records)-1].Value.Received.Time()) {
		return nil, model.ErrInvalidResult
	}
	return index, nil
}

// Validate 在消耗下一轮账户额度前核对上一轮是否满足单次目录的完整性要求。
// 调用方另核原查询和结果确实属于同一轮，并确认当前账户及留存权限。
func (w NoticeList) Validate() error {
	_, err := w.byID()
	return err
}

// CompareNotices 比较同一已获权渠道、证券与分类的两次完整目录，不发请求。
// 每次从零偏移读到所报总数，不能带日期过滤，两轮取得时间不得交叠。
// 按后次目录顺序返回新增及变动项。前次编号消失时保留其他差异并按 previous.N 报缺口，
// N 为前次列表中从 1 开始的位置。缺口不能判作撤回，标题相同也不会合并不同编号。
func CompareNotices(before, after NoticeList) (model.Result[NoticeChange], error) {
	var out model.Result[NoticeChange]
	if before.Query.Stock != after.Query.Stock || before.Query.Type != after.Query.Type {
		return out, model.ErrInvalidRequest
	}
	old, err := before.byID()
	if err != nil {
		return out, err
	}
	current, err := after.byID()
	if err != nil {
		return out, err
	}
	first := after.Result.Records[0].Value
	if before.Result.Records[0].Value.Upstream != first.Upstream {
		return out, guanchao.ErrSnapshotChanged
	}
	if !first.Received.Time().After(before.Result.Meta.Collected.Time()) {
		return out, model.ErrTimeUncertain
	}

	out.Meta = model.Provenance{Source: Source, Method: model.MethodCompute, Origin: model.OriginDerived,
		Coverage: after.Result.Meta.Coverage, Precision: model.PrecisionUnknown, Collected: after.Result.Meta.Collected}
	out.Completeness = model.Complete
	for _, row := range after.Result.Records {
		v := row.Value
		change := NoticeChange{Current: v}
		if i, found := old[v.ID]; found {
			prev := before.Result.Records[i].Value
			if noticeFields(prev) == noticeFields(v) && prev.HasLink == v.HasLink {
				continue
			}
			change.Previous = &prev
		}
		out.Records = append(out.Records, model.Record[NoticeChange]{Value: change})
	}
	for i, row := range before.Result.Records {
		if _, found := current[row.Value.ID]; found {
			continue
		}
		out.Completeness = model.Partial
		out.Failures = append(out.Failures, model.Failure{
			Instrument: &before.Query.Stock, Object: fmt.Sprintf("previous.%d", i+1),
			Coverage: out.Meta.Coverage, Err: model.NewError(model.ErrNotCovered, guanchao.ErrSnapshotChanged),
		})
	}
	return out, out.Err()
}
