package ashareapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// MarketFlash 只交付已获权全市场快讯索引。付费端点的原响应带正文，须先核实第三方内容处理权。
const MarketFlash Product = "market_flash"

// FlashKey 表示本账户某条原报的来源、编号和原始时间。不能证明内容版本不变。
type FlashKey struct {
	Upstream, Publisher, ID, RawTime string
}

// FlashQuery 从最新一页开始。Limit 是每页 1 到 200 行，MaxPages 是本次请求次数上限。
// 首次读取最新一页并核完最晚一秒的并列项。续取时将 FlashBoundary 的整组结果填入
// Previous，回读至该秒结束，包含原有项。不能用上次的翻页偏移跨窗口恢复。
type FlashQuery struct {
	Limit, MaxPages int
	Previous        []FlashKey
}

// FlashItem 是快讯元数据。Publisher 取行内来源，缺失时不从传输标签或标题补充。
// RawTime 的时区和首发语义未核。HasLink、HasContent 不表示链接永久有效或享有使用权。
// Index 为来源页偏移，Row 为从 1 开始的页内行号。Overlap 仅表示与旧边界键相同。
type FlashItem struct {
	AccountDelivery
	Publisher, ID, RawTime, Title string
	HasLink, HasContent, Overlap  bool
	Index, Row                    int
}

// Key 用于同一产品和授权范围内核对重叠项。
func (v FlashItem) Key() FlashKey {
	return FlashKey{Upstream: v.Upstream, Publisher: v.Publisher, ID: v.ID, RawTime: v.RawTime}
}

// FlashBoundary 返回结果首秒的全部键。处理结果和保存这批键应同时确认。
// 发生部分失败时不能保存新边界，应保留此前已确认的整组键。
func FlashBoundary(r model.Result[FlashItem]) ([]FlashKey, error) {
	if err := r.Err(); err != nil {
		return nil, err
	}
	if r.Meta.Source != Source || r.Meta.Method != model.MethodOnline || r.Meta.Collected == nil || len(r.Records) == 0 {
		return nil, model.ErrInvalidResult
	}
	var keys []FlashKey
	for _, rec := range r.Records {
		if rec.Value.RawTime != r.Records[0].Value.RawTime {
			break
		}
		keys = append(keys, rec.Value.Key())
	}
	return keys, nil
}

var flashScope = guanchao.Scope{Market: "GLOBAL", Granularity: "event"}
var flashEP = guanchao.NewEndpoint[FlashQuery, FlashItem]("news.reported_flash", func(q FlashQuery) (guanchao.Scope, error) {
	if q.Limit < 1 || q.Limit > 200 || q.MaxPages < 1 || q.MaxPages > math.MaxInt/q.Limit {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	seen := make(map[FlashKey]bool)
	for _, k := range q.Previous {
		if !label.MatchString(k.Upstream) || strings.TrimSpace(k.ID) == "" || !noticeTime(k.RawTime) || k.RawTime != q.Previous[0].RawTime || k.Upstream != q.Previous[0].Upstream || seen[k] {
			return guanchao.Scope{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
		}
		seen[k] = true
	}
	return flashScope, nil
})

// FlashEndpoint 查询一次最新窗口或从已确认的同秒边界续取。保留来源倒序及同秒原序。
func FlashEndpoint() *guanchao.Endpoint[FlashQuery, FlashItem] {
	ep := *flashEP
	return &ep
}

func (a *account) registerFlash(c *guanchao.Client) error {
	return guanchao.RegisterFor(c, FlashEndpoint(), Source, model.MethodOnline, []guanchao.Scope{flashScope},
		builtin.Bind(Source, model.MethodOnline, a.flash), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

type flashMeta struct {
	Returned, Index *int
	Next            *int `json:"next_index"`
}

type flashIdentity struct{ publisher, id string }

type flashWindow struct {
	result                   model.Result[FlashItem]
	upstream, boundary, last string
	pending                  map[FlashKey]bool
	seen                     map[flashIdentity]int
}

func (w *flashWindow) fail(object string, kind model.ErrorKind, cause error) {
	r := &w.result
	r.Failures = append(r.Failures, model.Failure{Object: object, Coverage: r.Meta.Coverage, Err: model.NewError(kind, cause)})
}

func (w *flashWindow) rows(data []json.RawMessage, delivery AccountDelivery, index int, initial bool) {
	r := &w.result
	for i, b := range data {
		var v struct{ ID, Source, Time, Title, URL, Content string }
		name := fmt.Sprintf("row.%d", index+i+1)
		if strictjson.DecodeExtensible(b, &v) != nil || strings.TrimSpace(v.ID) == "" || !noticeTime(v.Time) {
			w.fail(name, model.ErrProtocol, guanchao.ErrTruncated)
			continue
		}
		item := FlashItem{AccountDelivery: delivery, ID: v.ID, Publisher: v.Source, RawTime: v.Time, Title: v.Title,
			HasLink: v.URL != "", HasContent: v.Content != "", Index: index, Row: i + 1}
		// 在过滤旧消息之前检查同号异文。较早版本也可能是这一页出现的冲突。
		key := flashIdentity{v.Source, v.ID}
		if pos, ok := w.seen[key]; ok {
			if pos < 0 {
				continue
			}
			old := r.Records[pos].Value
			if old.RawTime != v.Time || old.Title != v.Title || old.HasContent != item.HasContent || old.HasLink != item.HasLink {
				w.seen[key] = -1
				w.fail(name, model.ErrData, errors.Join(guanchao.ErrKeyConflict, guanchao.ErrTruncated))
			} else {
				w.fail(name, model.ErrProtocol, errors.Join(guanchao.ErrRepeatedPage, guanchao.ErrTruncated))
			}
			continue
		}
		if w.last != "" && v.Time > w.last {
			w.fail(name, model.ErrProtocol, errors.Join(guanchao.ErrSnapshotChanged, guanchao.ErrTruncated))
			continue
		}
		w.last = v.Time
		if w.boundary == "" {
			w.boundary = w.last
		}
		if !initial && w.last < w.boundary {
			continue
		}
		w.seen[key] = len(r.Records)
		item.Overlap = w.pending[item.Key()]
		delete(w.pending, item.Key())
		meta := r.Meta
		r.Records = append(r.Records, model.Record[FlashItem]{Value: item, Meta: &meta})
	}
}

func (w *flashWindow) finish() model.Result[FlashItem] {
	r := w.result
	r.Completeness = model.Complete
	if len(r.Failures) > 0 {
		r.Records = slices.DeleteFunc(r.Records, func(row model.Record[FlashItem]) bool {
			return w.seen[flashIdentity{row.Value.Publisher, row.Value.ID}] < 0
		})
		r.Completeness = model.Partial
		if len(r.Records) == 0 {
			r.Completeness = model.Failed
		}
	}
	return r
}

func (a *account) flash(ctx context.Context, q FlashQuery, cursor string) (guanchao.Page[FlashItem], error) {
	var page guanchao.Page[FlashItem]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	w := flashWindow{pending: make(map[FlashKey]bool), seen: make(map[flashIdentity]int)}
	r := &w.result
	r.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Origin: model.OriginRaw, Precision: model.PrecisionUnknown, Coverage: model.Coverage{Market: flashScope.Market}}
	for _, k := range q.Previous {
		w.pending[k] = true
		w.upstream, w.boundary = k.Upstream, k.RawTime
	}
	for n := 0; n < q.MaxPages; n++ {
		index := n * q.Limit
		initial := index == 0 && len(q.Previous) == 0
		object := fmt.Sprintf("index.%d", index)
		raw, err := a.read(ctx, "flash", url.Values{"index": {strconv.Itoa(index)}, "limit": {strconv.Itoa(q.Limit)}})
		if !raw.Received.Time().IsZero() {
			r.Meta.Collected = &raw.Received
		}
		if err != nil {
			kind := failureKind(err)
			if !initial {
				err = errors.Join(err, guanchao.ErrTruncated)
			}
			w.fail(object, kind, err)
			break
		}
		if raw.limited() {
			w.fail("rate", model.ErrRateLimited, nil)
		}
		if raw.ServiceStale || raw.Degraded {
			w.fail("freshness", model.ErrNotCovered, nil)
		}
		if w.upstream != "" && raw.Upstream != w.upstream {
			w.fail(object, model.ErrProtocol, errors.Join(guanchao.ErrSnapshotChanged, guanchao.ErrTruncated))
			break
		}
		w.upstream = raw.Upstream
		var data []json.RawMessage
		var m flashMeta
		if json.Unmarshal(raw.Data, &data) != nil || data == nil || len(data) > q.Limit ||
			strictjson.DecodeExtensible(raw.Meta, &m) != nil || m.Returned == nil || *m.Returned != len(data) || m.Index == nil || *m.Index != index ||
			m.Next != nil && (len(data) != q.Limit || *m.Next != index+q.Limit) {
			w.fail(object, model.ErrProtocol, guanchao.ErrTruncated)
			break
		}
		if len(data) == 0 {
			if initial && len(r.Failures) == 0 {
				r.Completeness = model.NotCovered
				page.Result = *r
				return page, nil
			}
			w.fail(object, model.ErrNotCovered, guanchao.ErrTruncated)
			break
		}
		w.rows(data, raw.AccountDelivery, index, initial)
		// 上一次的最晚一秒可能跨页。看到更早的时间才能确定已走到该秒之后。
		if w.last < w.boundary || m.Next == nil {
			if len(w.pending) > 0 {
				w.fail("previous", model.ErrNotCovered, errors.Join(guanchao.ErrSnapshotChanged, guanchao.ErrTruncated))
			} else if w.last == w.boundary && len(data) == q.Limit {
				w.fail(object, model.ErrNotCovered, guanchao.ErrTruncated)
			}
			break
		}
		if len(r.Failures) > 0 {
			w.fail("next", model.ErrNotCovered, guanchao.ErrTruncated)
			break
		}
		if n+1 == q.MaxPages {
			w.fail("next", model.ErrNotCovered, errors.Join(guanchao.ErrPageLimit, guanchao.ErrTruncated))
		}
	}
	page.Result = w.finish()
	return page, nil
}
