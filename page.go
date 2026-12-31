package guanchao

import (
	"errors"
	"math"
	"slices"
	"strconv"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var (
	// ErrCursor 表示游标失效、循环或续点与请求不匹配。
	ErrCursor = errors.New("invalid pagination cursor")
	// ErrRepeatedPage 表示同一查询的非空页在不同位置重复出现。
	ErrRepeatedPage = errors.New("source repeated a page")
	// ErrPageLimit 表示还有待确认范围，但本次调用的页数预算已用完。
	ErrPageLimit = errors.New("pagination limit reached")
	// ErrTruncated 表示来源未证明已覆盖整个请求。
	ErrTruncated = errors.New("incomplete pagination")
	// ErrSnapshotChanged 表示分页期间来源快照变更。
	ErrSnapshotChanged = errors.New("source snapshot changed")
	// ErrKeyConflict 表示业务键相同、记录内容却不同。
	ErrKeyConflict = errors.New("conflicting values for record key")
)

// PageInfo 提供来源明确给出的分页证据。游标来源仍直接填写 Page.Next。
// 页码来源填写从 1 开始的 Number 和 More，由客户端生成下一页游标。
// Total 是当前请求窗口的唯一记录总数，按业务键消费的 Stream 和 QueryBatch 做精确核对。
// Snapshot 是可选的稳定版本标识，提供后每页必须一致。Truncated 表示来源明确报告截断。
type PageInfo struct {
	Number    int
	More      bool
	Total     *int
	Truncated bool
	Snapshot  string `json:"-"`
}

// String 不暴露来源的快照标识。
func (PageInfo) String() string { return "PageInfo" }

// GoString 防止 %#v 展开来源快照。
func (p PageInfo) GoString() string { return p.String() }

// PageNumber 将 FetchPage 收到的空游标解释为第一页。后续页使用规范十进制页码。
func PageNumber(cursor string) (int, error) {
	if cursor == "" {
		return 1, nil
	}
	n, err := strconv.Atoi(cursor)
	if err != nil || n < 2 || strconv.Itoa(n) != cursor {
		return 0, model.NewError(model.ErrInvalidRequest, ErrCursor)
	}
	return n, nil
}

// 页码来源由客户端生成下一页游标，只有游标来源的 More 才要求提供 Next。
func (p Page[T]) truncated() bool {
	return p.Info.Truncated || p.Info.Number == 0 && p.Info.More && p.Next == ""
}

func pageBoundary[T any](page Page[T], cursor string) (Page[T], error) {
	info := page.Info
	if info.Total != nil && *info.Total < 0 {
		return Page[T]{}, model.ErrProtocol
	}
	if info.Number != 0 {
		n, err := PageNumber(cursor)
		if err != nil || n != info.Number || page.Next != "" || info.More && n == math.MaxInt {
			return Page[T]{}, model.NewError(model.ErrProtocol, ErrCursor)
		}
		if info.More {
			page.Next = strconv.Itoa(n + 1)
		}
	}
	if cursor != "" && page.Next == cursor {
		return Page[T]{}, model.NewError(model.ErrProtocol, ErrCursor)
	}
	if page.truncated() {
		page.Next = ""
		markTruncated(&page.Result)
		return page, page.Result.Err()
	}
	return page, nil
}

func markTruncated[T any](r *model.Result[T]) {
	r.Completeness = model.Partial
	for _, f := range r.Failures {
		if errors.Is(f.Err, ErrTruncated) {
			return
		}
	}
	// 保留原有失败，不写入适配器切片的剩余容量。
	r.Failures = append(slices.Clip(r.Failures), model.Failure{Coverage: r.Meta.Coverage, Err: model.NewError(model.ErrNotCovered, ErrTruncated)})
}
