package stock

import (
	"context"
	"errors"
	"reflect"
	"slices"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ReportedItem 对应一个完整证券标识。Positions 是它在原始输入中出现的所有位置，从零起。
// 字段缺失时 Quote 和 Err 可同时非空。冲突时不选取任何一条，保留所有不同值和等值重复。
type ReportedItem struct {
	ID                 model.InstrumentID
	Positions          []int
	Status             QuoteStatus
	Quote              *ReportedQuote
	Meta               *model.Provenance // Quote 的实际出处，冲突时留空。
	Repeats, Conflicts []ReportedQuote
	Failures           []model.Failure
	Skipped            bool
	Err                error `json:"-"`
}

// ReportedChunk 描述 Items[First:First+Count] 这一组的来源读取结果。
// Rows 含重复行，Total 仅在完整读取且上游声明唯一记录数时提供。
// Skipped 表示停止后没有分派这一组。分派后在客户端或准入层失败也可能没有发送请求。
type ReportedChunk struct {
	First, Count, Rows int
	Total              *int
	SourceState        model.Completeness
	Failures           []model.Failure // 无法归属单券的错误。
	Skipped            bool
	Err                error `json:"-"`
}

// ReportedBatch 按首次输入顺序返回同一来源的逐券报告。
// 完整性仅描述本次指定范围内的数据和字段，不能证明时效或跨批同步。
type ReportedBatch struct {
	Source       string
	Method       model.Method
	Completeness model.Completeness
	Items        []ReportedItem
	Chunks       []ReportedChunk
}

const tickFlowBatchSize = 5

var reportedBatch = guanchao.NewEndpoint[[]model.InstrumentID, ReportedQuote]("stock.reported_batch", func(ids []model.InstrumentID) (guanchao.Scope, error) {
	if len(ids) == 0 || len(ids) > tickFlowBatchSize {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	for i, id := range ids {
		if !validReportedID(id) || slices.Contains(ids[:i], id) {
			return guanchao.Scope{}, model.ErrInvalidRequest
		}
	}
	return guanchao.Scope{Market: model.MarketCN, Asset: model.AssetStock, Granularity: "snapshot"}, nil
})

// ReportedBatchEndpoint 是一次原生多券请求。日常使用 QueryReportedBatch 自动分组、核对及处理失败。
func ReportedBatchEndpoint() *guanchao.Endpoint[[]model.InstrumentID, ReportedQuote] {
	ep := *reportedBatch
	return &ep
}

func validReportedID(id model.InstrumentID) bool {
	return id.Validate() == nil && id.Market == model.MarketCN && id.Asset == model.AssetStock && cnVenue(id.Venue)
}

// QueryReportedBatch 按指定来源逐组取数。TickFlow 账号 REST 每组至多五只，其他来源逐只调用
// ReportedQuoteEndpoint。拒权、限额、截断或取消后不再分派。已确认的记录与缺口一并返回。
func QueryReportedBatch(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, ids []model.InstrumentID) (ReportedBatch, error) {
	return queryReported(ctx, c, sel, ids, false, 0)
}

func queryReported(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, ids []model.InstrumentID, market bool, maxBatches int) (ReportedBatch, error) {
	if c == nil || len(ids) == 0 {
		return ReportedBatch{}, model.ErrInvalidRequest
	}
	out := ReportedBatch{Source: sel.Source, Method: sel.Method}
	seen := make(map[model.InstrumentID]int, len(ids))
	var unique []model.InstrumentID
	for pos, id := range ids {
		if !validReportedID(id) {
			return ReportedBatch{}, model.ErrInvalidRequest
		}
		i, ok := seen[id]
		if !ok {
			i = len(unique)
			seen[id] = i
			unique = append(unique, id)
			out.Items = append(out.Items, ReportedItem{ID: id})
		}
		out.Items[i].Positions = append(out.Items[i].Positions, pos)
	}
	size := 1
	if market {
		size = len(unique)
	} else if sel.Source == builtin.TickFlow && sel.Method == model.MethodOnline {
		size = tickFlowBatchSize
	}
	var stop error
	if maxBatches > 0 && (len(unique)-1)/size+1 > maxBatches {
		stop = model.NewError(model.ErrQuota, ErrSnapshotBudget)
	}
	for first := 0; first < len(unique); first += size {
		end := min(first+size, len(unique))
		chunk := ReportedChunk{First: first, Count: end - first}
		items := out.Items[first:end]
		if stop == nil && ctx.Err() != nil {
			stop = reportedCancellation(ctx.Err())
		}
		if stop != nil {
			chunk.skip(items, stop)
		} else {
			var raw model.Result[ReportedQuote]
			var err error
			if market {
				raw, chunk.Total, err = guanchao.QueryWithTotal(ctx, c, ReportedMarketEndpoint(), sel, unique)
			} else if size == 1 {
				raw, chunk.Total, err = guanchao.QueryWithTotal(ctx, c, ReportedQuoteEndpoint(), sel, unique[first])
			} else {
				raw, chunk.Total, err = guanchao.QueryWithTotal(ctx, c, ReportedBatchEndpoint(), sel, unique[first:end:end])
			}
			chunk.reconcile(items, raw, err)
			stop = reportedStop(chunk.Err)
		}
		out.Chunks = append(out.Chunks, chunk)
	}
	err := out.finish()
	return out, err
}

func reportedCancellation(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return model.NewError(model.ErrTimeout, err)
	}
	return model.NewError(model.ErrCanceled, err)
}

func reportedStop(err error) error {
	for _, kind := range []model.ErrorKind{model.ErrUnauthorized, model.ErrRateLimited, model.ErrQuota, model.ErrCanceled, model.ErrTimeout} {
		if errors.Is(err, kind) {
			return model.NewError(kind, err)
		}
	}
	if errors.Is(err, guanchao.ErrTruncated) || errors.Is(err, guanchao.ErrPageLimit) || errors.Is(err, guanchao.ErrCursor) || errors.Is(err, guanchao.ErrSnapshotChanged) {
		return model.NewError(model.ErrNotCovered, err)
	}
	return nil
}

func (ch *ReportedChunk) skip(items []ReportedItem, err error) {
	ch.Skipped, ch.Err = true, err
	for i := range items {
		items[i].Skipped, items[i].Status, items[i].Err = true, QuoteFailed, err
	}
}

func (ch *ReportedChunk) reconcile(items []ReportedItem, raw model.Result[ReportedQuote], readErr error) {
	ch.Rows, ch.SourceState = len(raw.Records), raw.Completeness
	byID := make(map[model.InstrumentID]*ReportedItem, len(items))
	for i := range items {
		byID[items[i].ID] = &items[i]
	}
	causes := []error{readErr}
	for _, f := range raw.Failures {
		if f.Instrument != nil {
			if item := byID[*f.Instrument]; item != nil {
				item.Failures = append(item.Failures, f)
				item.Err = errors.Join(item.Err, f.Err)
				continue
			}
			causes = append(causes, model.ErrProtocol)
		}
		ch.Failures = append(ch.Failures, f)
	}
	distinct := 0
	for _, r := range raw.Records {
		q := r.Value
		item := byID[q.ID]
		if item == nil {
			f := model.Failure{Object: "unexpected", Coverage: raw.Meta.Coverage, Err: model.NewError(model.ErrProtocol, model.ErrInvalidInstrumentID)}
			if validReportedID(q.ID) {
				f.Instrument = &q.ID
			}
			ch.Failures = append(ch.Failures, f)
			causes = append(causes, f.Err)
			continue
		}
		if item.Quote == nil && len(item.Conflicts) == 0 {
			distinct++
		}
		if err := item.add(q); err != nil {
			if item.Quote == nil {
				item.Meta = nil
			}
			item.Err = errors.Join(item.Err, err)
			causes = append(causes, err)
		} else {
			item.Meta = r.Meta
			if item.Meta == nil {
				item.Meta = &raw.Meta
			}
		}
		if q.Reason == "rate_limited" || q.Reason == "upstream_rate_limited" || q.RetryAfter != nil && *q.RetryAfter > 0 {
			item.Err = errors.Join(item.Err, model.ErrRateLimited)
			causes = append(causes, model.ErrRateLimited)
		}
	}
	if ch.Total != nil && distinct != *ch.Total {
		// 来源总数针对整组，不能把差异只归因于出现重复行的证券或场所。
		mismatch := model.NewError(model.ErrProtocol, nil)
		if distinct < *ch.Total {
			mismatch = model.NewError(model.ErrNotCovered, guanchao.ErrTruncated)
		}
		ch.Failures = append(ch.Failures, model.Failure{Object: "total", Coverage: raw.Meta.Coverage, Err: mismatch})
		causes = append(causes, mismatch)
	}
	for i := range items {
		item := &items[i]
		if item.Status != "" {
			if len(items) == 1 && readErr != nil && item.Err == nil {
				item.Err = readErr
			}
			continue
		}
		if item.Err == nil {
			item.Err = readErr
			if item.Err == nil {
				item.Err = model.NewError(model.ErrNotCovered, ErrMissingQuote)
				causes = append(causes, item.Err)
			}
		}
		switch {
		case errors.Is(item.Err, ErrMissingQuote):
			item.Status = QuoteMissing
		case errors.Is(item.Err, model.ErrUnsupported) || errors.Is(item.Err, model.ErrNotCovered) && reportedStop(item.Err) == nil:
			item.Status = QuoteUncovered
		default:
			item.Status = QuoteFailed
		}
	}
	ch.Err = errors.Join(causes...)
}

func (item *ReportedItem) add(q ReportedQuote) error {
	if item.Quote == nil && len(item.Conflicts) == 0 {
		item.Quote, item.Status = &q, QuoteReported
		return nil
	}
	same := func(v ReportedQuote) bool {
		v.Received = q.Received
		return reflect.DeepEqual(v, q)
	}
	if item.Quote != nil && same(*item.Quote) || slices.ContainsFunc(item.Conflicts, same) {
		item.Repeats = append(item.Repeats, q)
		return model.NewError(model.ErrProtocol, ErrDuplicateQuote)
	}
	if item.Quote != nil {
		item.Conflicts = append(item.Conflicts, *item.Quote)
		item.Quote = nil
	}
	item.Conflicts = append(item.Conflicts, q)
	item.Status = QuoteConflict
	return model.NewError(model.ErrData, guanchao.ErrKeyConflict)
}

func (b *ReportedBatch) finish() error {
	var causes []error
	for _, ch := range b.Chunks {
		if ch.Err != nil {
			causes = append(causes, ch.Err)
		}
		if ch.Skipped {
			break
		}
	}
	b.Completeness = model.Complete
	if len(causes) > 0 {
		b.Completeness = model.NotCovered
		for _, v := range b.Items {
			if v.Quote != nil {
				b.Completeness = model.Partial
				causes = append(causes, model.ErrPartial)
				break
			}
			if v.Status != QuoteUncovered {
				b.Completeness = model.Failed
			}
		}
	}
	return errors.Join(causes...)
}
