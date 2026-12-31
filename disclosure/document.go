package disclosure

import (
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// DocumentRequest 指定公告条目中某一渠道的具体版本和该版本的一份材料。
// Part 须来自有权访问的原件目录，不能用公告标题、分组编号或签名地址代替。
// ExpectedBytes 为零时表示未取得可信原始长度。
type DocumentRequest struct {
	Source        content.ID
	Part          string
	Kind          content.Kind
	AsOf          time.Time
	ExpectedBytes int64
}

// Resource 在同一公告下按来源标识及版本定位材料，检查截至 AsOf 的可见性。
// 只生成访问请求，不取正文或自动获取授权。读自备文件用 content.OpenFile，
// 向另行注册的获权来源按件请求用 content.OpenRemote。
func (it Item) Resource(q DocumentRequest) (content.Resource, error) {
	if it.Kind != Notice || q.Source.Validate() != nil || q.AsOf.IsZero() {
		return content.Resource{}, model.ErrInvalidRequest
	}
	var match *Record
	for i := range it.Sources {
		r := &it.Sources[i]
		if r.Origin.ID != q.Source {
			continue
		}
		id, trusted := r.identity()
		if match != nil || it.ID != id || it.Trusted != trusted || it.Day != r.Day || it.Event != r.Event {
			return content.Resource{}, model.NewError(model.ErrData, guanchao.ErrKeyConflict)
		}
		match = r
	}
	if match == nil {
		return content.Resource{}, model.NewError(model.ErrNotCovered, content.ErrUnavailable)
	}
	r := content.Resource{Origin: match.Origin.Clone(), Market: match.Instrument.Market, Kind: q.Kind, Part: q.Part, AsOf: q.AsOf, ExpectedBytes: q.ExpectedBytes}
	if err := r.Validate(); err != nil {
		return content.Resource{}, err
	}
	return r, nil
}
