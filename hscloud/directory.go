package hscloud

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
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
	return ashare.InSHSZRange(r.Stock) && validDocument(r.Table, r.URLID)
}

func validDocument(table, id string) bool {
	if id == "" || len(id) > 19 || table == "" || !utf8.ValidString(table) || strings.TrimSpace(table) != table ||
		strings.ContainsAny(table, "?#") || strings.Contains(table, "://") || strings.IndexFunc(table, unicode.IsControl) >= 0 {
		return false
	}
	for _, b := range id {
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

// MarketRequest 指定沪深两地公告目录的一页。日期、页码、数量和分类的限制同 DirectoryRequest。
// 只有显式授权 MarketOriginals 才能查询。不含证券代码参数。
type MarketRequest struct {
	Dates      model.DateRange
	Page, Size int
	Type       string
}

// MarketEntry 只保留服务原报。Code 不带场所，未核清当期代码映射前不能生成证券身份或请求原件。
type MarketEntry struct {
	Code, Table, URLID       string
	Day                      model.Date
	Name, Type, Title, Media string
	FileType, PID            string
	Page, Row                int
	PageCount                string
}

func (q DirectoryRequest) window() MarketRequest {
	return MarketRequest{q.Dates, q.Page, q.Size, q.Type}
}

func (q MarketRequest) valid() bool {
	return q.Dates.Validate() == nil && q.Page > 0 && q.Size >= 1 && q.Size <= 200 && (q.Type == "" || category(q.Type))
}

var marketEP = gc.NewEndpoint[MarketRequest, MarketEntry]("disclosure.reported_market_originals", func(q MarketRequest) (gc.Scope, error) {
	if !q.valid() {
		return gc.Scope{}, model.ErrInvalidRequest
	}
	s := scope("", "day")
	s.Dates = &q.Dates
	return s, nil
})

// MarketEndpoint 查询沪深公告原报的一页，不自动翻页或生成增量续点。
func MarketEndpoint() *gc.Endpoint[MarketRequest, MarketEntry] { ep := *marketEP; return &ep }

var directoryEP = gc.NewEndpoint[DirectoryRequest, Entry]("disclosure.reported_originals", func(q DirectoryRequest) (gc.Scope, error) {
	if !ashare.InSHSZRange(q.Stock) {
		return gc.Scope{}, model.ErrUnsupported
	}
	if !q.window().valid() {
		return gc.Scope{}, model.ErrInvalidRequest
	}
	s := scope(q.Stock.Venue, "day")
	s.Dates = &q.Dates
	return s, nil
})

// DirectoryEndpoint 查询一页公告。不自动翻页、读取正文或向文件站请求。
func DirectoryEndpoint() *gc.Endpoint[DirectoryRequest, Entry] { ep := *directoryEP; return &ep }

func (p provider) directory(ctx context.Context, q DirectoryRequest, cursor string) (gc.Page[Entry], error) {
	return readPage(ctx, p, Originals, q.window(), q.Stock, cursor, func(m MarketEntry) Entry {
		return Entry{Reference: Reference{q.Stock, m.Table, m.URLID}, Day: m.Day, Name: m.Name, Type: m.Type,
			Title: m.Title, Media: m.Media, FileType: m.FileType, PID: m.PID, Page: m.Page, Row: m.Row, PageCount: m.PageCount}
	})
}

func (p provider) market(ctx context.Context, q MarketRequest, cursor string) (gc.Page[MarketEntry], error) {
	return readPage(ctx, p, MarketOriginals, q, model.InstrumentID{}, cursor, func(m MarketEntry) MarketEntry { return m })
}

func readPage[T any](ctx context.Context, p provider, product Product, q MarketRequest, stock model.InstrumentID, cursor string, convert func(MarketEntry) T) (gc.Page[T], error) {
	var page gc.Page[T]
	if cursor != "" {
		return page, gc.ErrCursor
	}
	params := url.Values{"start_date": {string(q.Dates.Start)}, "end_date": {string(q.Dates.End)},
		"page_no": {strconv.Itoa(q.Page)}, "page_count": {strconv.Itoa(q.Size)}}
	if product == Originals {
		params.Set("secu_code", stock.Code)
	}
	if q.Type != "" {
		params.Set("info_type", q.Type)
	}
	out := &page.Result
	rows, err := p.read(ctx, product, Reference{Stock: stock}, nil, params, &out.Meta)
	if err != nil {
		return page, err
	}
	out.Meta.Precision = model.PrecisionDate
	out.Meta.Coverage.Dates = &q.Dates
	if len(rows) > q.Size {
		return gc.Page[T]{}, model.ErrProtocol
	}
	for i, v := range rows {
		row := MarketEntry{Code: v["secu_code"], Table: v["tname"], URLID: v["url_id"], Day: model.Date(v["info_publ_date"]),
			Name: v["secu_abbr"], Type: v["info_type"], Title: v["info_title"], Media: v["media"],
			FileType: v["file_type"], PID: v["pid"], Page: q.Page, Row: i + 1, PageCount: v["page_count"]}
		key := "row." + strconv.Itoa(i+1)
		if strings.TrimSpace(row.Code) == "" || product == Originals && row.Code != stock.Code || row.Day.Validate() != nil || !q.Dates.Contains(row.Day) ||
			q.Type != "" && row.Type != q.Type || v["page_no"] != "" && v["page_no"] != strconv.Itoa(q.Page) {
			missing(out, key, model.ErrData, nil)
			continue
		}
		if !validDocument(row.Table, row.URLID) {
			row.Table, row.URLID = "", ""
			missing(out, key+".reference", model.ErrData, nil)
		}
		out.Records = append(out.Records, model.Record[T]{Value: convert(row)})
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
