package interaction

import (
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Minutes 按本版原始调研记录和明确部件构造获权阅读请求。
// 不用关联公告编号替代原件身份。长度未知填零，截止时刻必填。
// 只核可见性和请求，不下载，也不证明拥有正文、存档或展示权。
func (r Report) Minutes(part string, kind content.Kind, asOf time.Time, expectedBytes int64) (content.Resource, error) {
	if asOf.IsZero() {
		return content.Resource{}, model.ErrInvalidRequest
	}
	res := content.Resource{Origin: r.Origin.Clone(), Market: model.MarketCN, Part: part, Kind: kind, AsOf: asOf, ExpectedBytes: expectedBytes}
	if err := res.Validate(); err != nil {
		return content.Resource{}, err
	}
	return res, nil
}
