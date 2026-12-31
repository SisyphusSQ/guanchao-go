// Package content 描述内容身份、原始出处与公开时点。索引入口不触发请求，获权原件须按件显式读取。
package content

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ID 是一个命名空间内的独立内容版本。编号与版本保留原始大小写及前导零。
// 来源侧 ID 的 Namespace 填渠道标识。跨源 ID 应使用经核实的签发主体命名空间。
type ID struct {
	Namespace string
	Value     string
	Version   string
}

var namespace = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,63}$`)

// Validate 检查三个组成部分，无法代替对编号来源和唯一性的核实。
func (id ID) Validate() error {
	if !namespace.MatchString(id.Namespace) || !identifier(id.Value) || !identifier(id.Version) {
		return model.ErrData
	}
	return nil
}

func identifier(s string) bool {
	return s != "" && utf8.ValidString(s) && strings.TrimSpace(s) == s && !strings.Contains(s, "://") && !strings.ContainsAny(s, "?#") && strings.IndexFunc(s, unicode.IsControl) < 0
}

// Key 为已校验的 ID 生成稳定的复合键。键可能含非公开编号，不写日志。
func (id ID) Key() string {
	return id.Namespace + "/" + strconv.Quote(id.Value) + "/" + strconv.Quote(id.Version)
}

// Origin 是某个渠道上这一版的发布依据。缺少获准的永久链接可留空 URL。
// Published 为零表示未知，不能据采集时间或文件名补齐。
type Origin struct {
	ID        ID
	Publisher string
	URL       string
	Published model.Publication
}

// Validate 校验来源身份、公开入口和已提供的时间证据，不判断使用许可和链接可达性。
func (o Origin) Validate() error {
	if o.ID.Validate() != nil || strings.TrimSpace(o.Publisher) == "" || o.URL != "" && !publicLink(o.URL) {
		return model.ErrData
	}
	if o.Published != (model.Publication{}) {
		if _, err := model.LatestPublished([]model.VersionTimes{{Published: o.Published}}); err != nil {
			return model.NewError(model.ErrData, err)
		}
	}
	return nil
}

var numeric = regexp.MustCompile(`^[0-9]+$`)

func publicLink(s string) bool {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.ForceQuery || strings.ContainsAny(s, "#\\") || strings.IndexFunc(s, unicode.IsSpace) >= 0 {
		return false
	}
	if u.RawQuery == "" {
		return true
	}
	// 只保留明确的永久数字标识。拒绝签名、临时参数和多值歧义，不静默改写入口。
	params, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(params) == 0 {
		return false
	}
	for key, values := range params {
		switch key {
		case "id", "docId", "announcementId", "stockCode":
			if len(values) != 1 || !numeric.MatchString(values[0]) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// VisibleAt 仅判断该版的可见性，日期级精度不足或时间未知时返回 model.ErrTimeUncertain。
func (o Origin) VisibleAt(asOf time.Time) (bool, error) {
	return o.Published.VisibleAt(asOf)
}

// Clone 复制出处及内部时间值，防止修改返回值影响后续查询。
func (o Origin) Clone() Origin {
	if o.Published.At != nil {
		at := *o.Published.At
		o.Published.At = &at
	}
	return o
}
