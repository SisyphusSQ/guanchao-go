// Package lawstar 只读取持有人获准处理的法律之星法规订阅增量响应。
// 不访问网络，不登录、下载、保存或转交正文及附件地址。
package lawstar

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Page 是一页 toQuery 原响应。Batch 是持有人核对的同一轮订阅标识，不含凭据。
// Collected 填实际取得该页的时刻，不用文件读取时间。Body 由调用方负责关闭。
type Page struct {
	Batch      string
	HTTPStatus int
	Collected  model.Instant
	Body       io.Reader `json:"-"`
}

// String 不展开输入流或批次标识。
func (Page) String() string { return "lawstar.Page" }

// GoString 不在调试输出中展开输入流。
func (p Page) GoString() string { return p.String() }

// Level 保留来源的三级效力分类。分类不能用来推断当前是否生效。
type Level struct {
	Level1ID, Level1Name string
	Level2ID, Level2Name string
	Level3ID, Level3Name string
}

// Change 是一次订阅中的原报索引。Page、Row 从 1 开始。LawID 不含法规版本号。
// Delete 为原始标记，Timeliness 为供应商返回时的标签。二者都不能代替正式废止依据。
// 数组只保留条数，nil 表示来源未给出数组，零表示本次返回空数组。
type Change struct {
	Batch, LawID, Title, Department, Number      string
	Page, Row, Count, PageSize, TotalPages       int
	Collected                                    model.Instant
	Published, Effective                         model.Date `json:",omitempty"`
	Delete, Timeliness                           string
	Levels                                       []Level
	AbolitionCount, AmendmentCount, HistoryCount *int `json:",omitempty"`
}

type pageData struct {
	Count, PageSize, TotalPage, Page *int
	LawData                          []json.RawMessage
}

type totals struct{ count, size, pages int }

func (d pageData) check(n int) (totals, error) {
	if d.Page == nil || d.PageSize == nil || d.Count == nil || d.TotalPage == nil ||
		d.LawData == nil || *d.Count < 0 || *d.PageSize < 1 {
		return totals{}, model.ErrProtocol
	}
	if *d.Page != n {
		return totals{}, guanchao.ErrTruncated
	}
	t := totals{*d.Count, *d.PageSize, *d.TotalPage}
	if t.count == 0 {
		if n != 1 || len(d.LawData) != 0 || t.pages < 0 || t.pages > 1 {
			return totals{}, model.ErrProtocol
		}
		return t, nil
	}
	if t.pages != 1+(t.count-1)/t.size || n > t.pages || len(d.LawData) != min(t.size, t.count-(n-1)*t.size) {
		return totals{}, guanchao.ErrTruncated
	}
	return t, nil
}

func status(code string) model.ErrorKind {
	switch code {
	case "401", "403":
		return model.ErrUnauthorized
	case "429":
		return model.ErrRateLimited
	default:
		return model.ErrProtocol
	}
}

func readPage(p Page) (pageData, model.ErrorKind) {
	if p.HTTPStatus < 100 || p.HTTPStatus > 599 {
		return pageData{}, model.ErrInvalidRequest
	}
	if p.HTTPStatus != 200 {
		return pageData{}, status(strconv.Itoa(p.HTTPStatus))
	}
	if p.Body == nil {
		return pageData{}, model.ErrInvalidRequest
	}
	body, err := io.ReadAll(p.Body)
	if err != nil {
		return pageData{}, model.ErrTransport
	}
	var wire struct {
		Code string
		Data json.RawMessage
	}
	if !utf8.Valid(body) || strictjson.DecodeExtensible(body, &wire) != nil {
		return pageData{}, model.ErrParse
	}
	if wire.Code != "200" {
		return pageData{}, status(wire.Code)
	}
	var data pageData
	if json.Unmarshal(wire.Data, &data) != nil {
		return pageData{}, model.ErrProtocol
	}
	return data, ""
}

func count(rows []json.RawMessage) *int {
	if rows == nil {
		return nil
	}
	n := len(rows)
	return &n
}

func decode(raw json.RawMessage, c *Change) error {
	var v struct {
		LawID, LawName, DeptName, IssuingNo          string
		ReleaseYearMonthDate, ImplementYearMonthDate string
		Delete, Timeliness                           string
		PotencyLevel                                 []Level
		AbolitionBasis, ModifyBasis, HistoryLine     []json.RawMessage
	}
	if json.Unmarshal(raw, &v) != nil {
		return model.ErrParse
	}
	c.LawID, c.Title, c.Department, c.Number = v.LawID, v.LawName, v.DeptName, v.IssuingNo
	c.Delete, c.Timeliness, c.Levels = v.Delete, v.Timeliness, v.PotencyLevel
	c.Published, c.Effective = model.Date(v.ReleaseYearMonthDate), model.Date(v.ImplementYearMonthDate)
	c.AbolitionCount, c.AmendmentCount, c.HistoryCount = count(v.AbolitionBasis), count(v.ModifyBasis), count(v.HistoryLine)
	if (content.ID{Namespace: "lawstar", Value: c.LawID, Version: c.Batch}).Validate() != nil ||
		c.Delete != "" && c.Delete != "是" && c.Delete != "否" {
		return model.ErrData
	}
	if c.Published != "" && c.Published.Validate() != nil || c.Effective != "" && c.Effective.Validate() != nil {
		return model.ErrInvalidTime
	}
	return nil
}

func (v Change) missing() bool {
	return strings.TrimSpace(v.Title) == "" || strings.TrimSpace(v.Department) == "" ||
		strings.TrimSpace(v.Number) == "" || v.Published == "" || v.Effective == "" ||
		v.Delete == "" || strings.TrimSpace(v.Timeliness) == "" ||
		!slices.ContainsFunc(v.Levels, func(l Level) bool {
			return strings.TrimSpace(l.Level1Name) != "" || strings.TrimSpace(l.Level2Name) != "" || strings.TrimSpace(l.Level3Name) != ""
		})
}

// ReadChanges 从第 1 页起按原顺序核对同一轮已获权响应。完整性仅针对该轮所报
// 条目及索引字段，不保证历史、跨轮衔接、法律时效或正文。空轮为未覆盖。
// 遇拒权、错页或批次不一致立即停止，保留此前可核的其他行。
// 返回的缺口按 page.N 或 page.N.row.M 定位，文号等字段缺失时仍交付已知部分。
func ReadChanges(pages []Page) (model.Result[Change], error) {
	var r model.Result[Change]
	if len(pages) == 0 || strings.TrimSpace(pages[0].Batch) == "" {
		return r, model.ErrInvalidRequest
	}
	r.Meta = model.Provenance{Source: "lawstar.subscription", Method: model.MethodFile, Origin: model.OriginRaw,
		Coverage: model.Coverage{Market: model.MarketCN}, Precision: model.PrecisionDate}
	fail := func(object string, kind model.ErrorKind, cause error) {
		r.Failures = append(r.Failures, model.Failure{Object: object, Coverage: r.Meta.Coverage, Err: model.NewError(kind, cause)})
	}
	seen := make(map[string]bool)
	var first totals
	for i, p := range pages {
		n := i + 1
		name := fmt.Sprintf("page.%d", n)
		if p.Batch != pages[0].Batch || i > 0 && n > first.pages {
			fail(name, model.ErrProtocol, guanchao.ErrSnapshotChanged)
			break
		}
		if p.Collected.Time().IsZero() || i > 0 && p.Collected.Time().Before(pages[i-1].Collected.Time()) {
			fail(name, model.ErrData, model.ErrInvalidTime)
			break
		}
		collected := p.Collected
		r.Meta.Collected = &collected
		data, kind := readPage(p)
		if kind != "" {
			fail(name, kind, nil)
			break
		}
		t, err := data.check(n)
		if err != nil {
			fail(name, model.ErrProtocol, err)
			break
		}
		if i == 0 {
			first = t
		} else if t != first {
			fail(name, model.ErrProtocol, guanchao.ErrSnapshotChanged)
			break
		}
		day, err := model.DateAt(p.Collected.Time(), "Asia/Shanghai")
		if err != nil {
			fail(name, model.ErrData, model.ErrInvalidTime)
			break
		}
		for j, raw := range data.LawData {
			obj := fmt.Sprintf("%s.row.%d", name, j+1)
			v := Change{Batch: p.Batch, Page: n, Row: j + 1, Collected: p.Collected, Count: t.count, PageSize: t.size, TotalPages: t.pages}
			if err := decode(raw, &v); err != nil {
				fail(obj, model.ErrData, err)
				continue
			}
			if _, exists := seen[v.LawID]; exists {
				seen[v.LawID] = true
				fail(obj, model.ErrData, guanchao.ErrKeyConflict)
				continue
			}
			seen[v.LawID] = false
			if v.missing() {
				fail(obj, model.ErrNotCovered, nil)
			}
			if v.Published > day {
				fail(obj, model.ErrNotCovered, model.ErrTimeUncertain)
			}
			meta := r.Meta
			r.Records = append(r.Records, model.Record[Change]{Value: v, Meta: &meta})
		}
		if n == len(pages) && n < first.pages {
			fail(fmt.Sprintf("page.%d", n+1), model.ErrNotCovered, guanchao.ErrTruncated)
		}
	}
	r.Completeness = model.Complete
	if len(r.Failures) > 0 {
		r.Records = slices.DeleteFunc(r.Records, func(v model.Record[Change]) bool { return seen[v.Value.LawID] })
		r.Completeness = model.Partial
		if len(r.Records) == 0 {
			r.Completeness = model.Failed
		}
	} else if len(r.Records) == 0 {
		r.Completeness = model.NotCovered
	}
	return r, r.Err()
}
