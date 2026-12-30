// Package httpquota 计算同一来源多个滑动窗口共同允许的最早发送时间。
package httpquota

import "time"

// Window 表示给定周期内允许的最多请求次数。两项必须为正。
type Window struct {
	Requests int
	Period   time.Duration
}

// Delay 接受按时间顺序记下的已发送请求。返回仍需保留的记录和最短等待时长。
// 调用方负责同步，只有在确定发送时才追加记录。刚好达到周期的记录已失效。
func Delay(now time.Time, issued []time.Time, windows []Window) ([]time.Time, time.Duration) {
	var longest, wait time.Duration
	for _, w := range windows {
		longest = max(longest, w.Period)
		if n := len(issued); n >= w.Requests {
			wait = max(wait, issued[n-w.Requests].Add(w.Period).Sub(now))
		}
	}
	for len(issued) > 0 && now.Sub(issued[0]) >= longest {
		issued = issued[1:]
	}
	return issued, wait
}
