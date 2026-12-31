package guanchao

import (
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/internal/httpquota"
)

// HTTPWindow 限制一个滑动周期内向来源主站发送的请求数。两项必须为正。
type HTTPWindow struct {
	Requests int
	Period   time.Duration
}

// WithHTTPQuota 为 WithHTTP 或 WithPublicDownload 的同一来源设置一个或多个滑动窗口。
// 各窗口同时生效，每次交给单跳传输的主站请求均计一次，独立文件站不重复计数。
// 仅在当前客户端内共享记录。重复设置、空窗口列表或非正数会拒绝该来源的请求。
func WithHTTPQuota(source string, windows ...HTTPWindow) Option {
	limits := make([]httpquota.Window, len(windows))
	valid := len(limits) > 0
	for i, window := range windows {
		limits[i] = httpquota.Window(window)
		if window.Requests <= 0 || window.Period <= 0 {
			valid = false
		}
	}
	return Option{apply: func(c *Client) {
		if !publicName.MatchString(source) {
			return
		}
		t := c.http[source]
		if t == nil {
			t = &httpTarget{quotaOnly: true}
			c.http[source] = t
		}
		if !valid || len(t.limit.windows) != 0 {
			c.http[source] = &httpTarget{}
			return
		}
		t.limit.windows = limits
	}}
}
