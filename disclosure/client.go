package disclosure

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
)

func scope(venue model.Venue, dates *model.DateRange) guanchao.Scope {
	return guanchao.Scope{Market: model.MarketCN, Venue: venue, Asset: model.AssetStock, Granularity: "day", Dates: dates}
}

func describe(q Query) (guanchao.Scope, error) {
	if !q.valid() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return scope(q.Venue, &q.Dates), nil
}

var noticeEndpoint = guanchao.NewEndpoint[Query, Item]("disclosure.notice", describe)
var hintEndpoint = guanchao.NewEndpoint[Query, Item]("disclosure.hint", describe)

// NoticeEndpoint 返回公告和修订查询端点。
func NoticeEndpoint() *guanchao.Endpoint[Query, Item] {
	ep := *noticeEndpoint
	return &ep
}

// HintEndpoint 返回 F10 提示查询端点。
func HintEndpoint() *guanchao.Endpoint[Query, Item] {
	ep := *hintEndpoint
	return &ep
}

type provider struct {
	idx  *Index
	kind Kind
}

func (p provider) register(c *guanchao.Client, ep *guanchao.Endpoint[Query, Item]) error {
	scopes := []guanchao.Scope{scope("", nil)}
	for _, v := range venues {
		scopes = append(scopes, scope(v, nil))
	}
	return guanchao.Register(c, ep, p.idx.source, model.MethodFile, scopes, p)
}

// RegisterNotices 注册自备文件的公告索引，缺失场所或日期在查询结果中报告。
func (idx *Index) RegisterNotices(c *guanchao.Client) error {
	return (provider{idx, Notice}).register(c, noticeEndpoint)
}

// RegisterHints 注册自备文件的 F10 提示索引。
func (idx *Index) RegisterHints(c *guanchao.Client) error {
	return (provider{idx, Hint}).register(c, hintEndpoint)
}

func (p provider) FetchPage(ctx context.Context, q Query, cursor string) (guanchao.Page[Item], error) {
	r, err := p.idx.query(ctx, q, p.kind)
	if err != nil && r.Completeness == "" {
		return guanchao.Page[Item]{}, err
	}
	total := len(r.Records)
	page := guanchao.Page[Item]{Result: r, Info: guanchao.PageInfo{Snapshot: p.idx.snapshot, Total: &total}}
	if cursor == "" && (q.PageSize == 0 || q.PageSize >= total) {
		return page, nil
	}

	// 文件、请求及证券目录实际映射共同绑定游标。游标只供同一查询续取。
	hash := sha256.New()
	encoder := json.NewEncoder(hash)
	if err := encoder.Encode([]any{p.idx.source, p.idx.snapshot, p.kind, q}); err != nil {
		return guanchao.Page[Item]{}, model.ErrInvalidRequest
	}
	for _, r := range r.Records {
		_ = encoder.Encode([]any{r.Value.Security, r.Value.Sources[0].Instrument})
	}
	prefix := fmt.Sprintf("%x.", hash.Sum(nil))
	start := 0
	if cursor != "" {
		raw, ok := strings.CutPrefix(cursor, prefix)
		start, err = strconv.Atoi(raw)
		if !ok || err != nil || start <= 0 || start >= total || strconv.Itoa(start) != raw || q.PageSize == 0 || start%q.PageSize != 0 {
			return guanchao.Page[Item]{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
		}
	}
	end := total
	if q.PageSize < total-start {
		end = start + q.PageSize
		page.Next = prefix + strconv.Itoa(end)
		// 本页的记录可完整交付，索引整体缺口随末页交付，避免中途丢失后续可用行。
		page.Result.Completeness = model.Complete
		page.Result.Failures = nil
	}
	page.Result.Records = r.Records[start:end:end]
	return page, nil
}
