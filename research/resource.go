package research

import (
	"context"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/content"
)

// Document 指定已核实的来源版本和部件。ExpectedBytes 为零表示未知。
type Document struct {
	Ref           Ref
	AsOf          time.Time
	Part          string
	Kind          content.Kind
	ExpectedBytes int64
}

// Resource 从原始目录按报告版本和截止时刻回查，构造具体原件请求。
// 身份或证券映射未确认时不返回访问请求，原目录与错误仍可通过 Resolve 查询。
// 只核请求，不授予正文、保存或展示权限，也不自动读取链接。
func (idx *Index) Resource(ctx context.Context, q Document) (content.Resource, error) {
	row, err := idx.Resolve(ctx, q.Ref, q.AsOf)
	if err != nil {
		return content.Resource{}, err
	}
	r := content.Resource{Origin: row.Origin, Market: row.Catalog.Market, Kind: q.Kind, Part: q.Part, ExpectedBytes: q.ExpectedBytes, AsOf: q.AsOf}
	if err := r.Validate(); err != nil {
		return content.Resource{}, err
	}
	return r, nil
}
