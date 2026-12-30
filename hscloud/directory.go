package hscloud

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	gc "github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// DirectoryRequest 只请求沪深一只股票的指定日期区间、指定页。Page 从 1 起，Size 为 1 至 200。
// Type 为空时不限分类，也可指定 10、20、50、70、99 中的一类。
type DirectoryRequest struct {
	Stock      model.InstrumentID
	Dates      model.DateRange
	Page, Size int
	Type       string
}

func category(s string) bool { return s == "10" || s == "20" || s == "50" || s == "70" || s == "99" }

// Reference 保留证券、目录表名和原始 url_id。不要用标题、pid 或版次代替。
// URLID 不等于临时链接，也不证明跨版唯一性。
type Reference struct {
	Stock        model.InstrumentID
	Table, URLID string
}

func (r Reference) valid() bool {
	if !ashare.InSHSZRange(r.Stock) || r.URLID == "" || len(r.URLID) > 19 ||
		r.Table == "" || !utf8.ValidString(r.Table) || strings.TrimSpace(r.Table) != r.Table ||
		strings.ContainsAny(r.Table, "?#") || strings.Contains(r.Table, "://") || strings.IndexFunc(r.Table, unicode.IsControl) >= 0 {
		return false
	}
	for _, b := range r.URLID {
		if b < '0' || b > '9' {
			return false
		}
	}
	return true
}

// Entry 是单页原报。日期不表示日内可知时刻。FileType、PID 与 PageCount
// 保留原始文字，不能据此推出附件归属、文件类型或总页数。
type Entry struct {
	Reference
	Day                      model.Date
	Name, Type, Title, Media string
	FileType, PID            string
	Page, Row                int
	PageCount                string
}

var directoryEP = gc.NewEndpoint[DirectoryRequest, Entry]("disclosure.reported_originals", func(q DirectoryRequest) (gc.Scope, error) {
	if !ashare.InSHSZRange(q.Stock) {
		return gc.Scope{}, model.ErrUnsupported
	}
	if q.Dates.Validate() != nil || q.Page < 1 || q.Size < 1 || q.Size > 200 || q.Type != "" && !category(q.Type) {
		return gc.Scope{}, model.ErrInvalidRequest
	}
	s := scope(q.Stock.Venue, "day")
	s.Dates = &q.Dates
	return s, nil
})

// DirectoryEndpoint 查询一页公告。不自动翻页、读取正文或向文件站请求。
func DirectoryEndpoint() *gc.Endpoint[DirectoryRequest, Entry] { ep := *directoryEP; return &ep }

func (p provider) directory(ctx context.Context, q DirectoryRequest, cursor string) (gc.Page[Entry], error) {
	var page gc.Page[Entry]
	if cursor != "" {
		return page, gc.ErrCursor
	}
	params := url.Values{"secu_code": {q.Stock.Code}, "start_date": {string(q.Dates.Start)}, "end_date": {string(q.Dates.End)},
		"page_no": {strconv.Itoa(q.Page)}, "page_count": {strconv.Itoa(q.Size)}}
	if q.Type != "" {
		params.Set("info_type", q.Type)
	}
	out := &page.Result
	rows, err := p.read(ctx, Originals, Reference{Stock: q.Stock}, nil, params, &out.Meta)
	if err != nil {
		return page, err
	}
	out.Meta.Precision = model.PrecisionDate
	out.Meta.Coverage.Dates = &q.Dates
	if len(rows) > q.Size {
		return gc.Page[Entry]{}, model.ErrProtocol
	}
	for i, v := range rows {
		row := Entry{Reference: Reference{q.Stock, v["tname"], v["url_id"]}, Day: model.Date(v["info_publ_date"]),
			Name: v["secu_abbr"], Type: v["info_type"], Title: v["info_title"], Media: v["media"],
			FileType: v["file_type"], PID: v["pid"], Page: q.Page, Row: i + 1, PageCount: v["page_count"]}
		key := "row." + strconv.Itoa(i+1)
		if v["secu_code"] != q.Stock.Code || row.Day.Validate() != nil || !q.Dates.Contains(row.Day) ||
			q.Type != "" && row.Type != q.Type || v["page_no"] != "" && v["page_no"] != strconv.Itoa(q.Page) {
			missing(out, key, model.ErrData, nil)
			continue
		}
		if !row.Reference.valid() {
			row.Reference = Reference{Stock: q.Stock}
			missing(out, key+".reference", model.ErrData, nil)
		}
		out.Records = append(out.Records, model.Record[Entry]{Value: row})
		if strings.TrimSpace(row.Title) == "" || !category(row.Type) || v["page_no"] == "" || row.PageCount == "" {
			missing(out, key+".metadata", model.ErrNotCovered, nil)
		}
	}
	// 页码没有快照和尾部保证，短页或零行也不能作为完整空集或跨日续点。
	missing(out, "page.coverage", model.ErrNotCovered, nil)
	if len(rows) == q.Size {
		missing(out, "page.limit", model.ErrNotCovered, gc.ErrTruncated)
	}
	return page, nil
}
