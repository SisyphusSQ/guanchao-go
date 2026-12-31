package usgs

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/quotereport"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Entry 是年度书目当次明确披露的字段。Edition 保留整段版本说明。
// PublicTime、ModifiedTime 没有统一时区，不能充当绝对可知时刻。
// PDFSize 仅为来源标注的近似体积，不能替代确切字节数。
type Entry struct {
	Year                                    int
	IndexID, DOI, Title, Publisher, Edition string
	PublicationDate, PublishedDate          model.Date
	RevisedDate                             model.Date `json:",omitempty"`
	PublicTime, ModifiedTime                string
	PDFListed                               bool
	PDFSize                                 string
	Received                                model.Instant
}

// Report 只在本次书目已核验唯一的官方文档时携带原件访问依据。
// 序列化只保留书目信息，需要访问原件须重新查目录并逐件获权。
type Report struct {
	Entry
	reference *Entry
}

// UnmarshalJSON 只恢复书目信息，不恢复或继承原件访问依据。
func (r *Report) UnmarshalJSON(b []byte) error {
	*r = Report{}
	return json.Unmarshal(b, &r.Entry)
}

// LandingPage 返回官方目录永久入口，不联网，不代表可用的原件。
func (e Entry) LandingPage() string {
	if e.IndexID != index(e.Year) || e.DOI != "10.3133/"+e.IndexID {
		return ""
	}
	return origin + "/publication/" + e.IndexID
}

func (e Entry) resource() content.Resource {
	id := content.ID{Namespace: Source, Value: e.DOI, Version: e.Edition}
	return content.Resource{Origin: content.Origin{ID: id, Publisher: e.Publisher, URL: e.LandingPage()}, Market: catalogScope.Market, Kind: content.PDF, Part: "document"}
}

func index(year int) string { return "mcs" + strconv.Itoa(year) }
func documentPath(year int) string {
	id := index(year)
	return origin + "/periodicals/" + id + "/" + id + ".pdf"
}

var annualEndpoint = guanchao.NewEndpoint[int, Report]("research.minerals_annual", func(year int) (guanchao.Scope, error) {
	if year < 1000 || year > time.Now().UTC().Year() {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return catalogScope, nil
})

// AnnualEndpoint 按四位出版年查该系列，过滤其他全文命中项。
// 只返回当前书目，不支持指定历史版本回放。
func AnnualEndpoint() *guanchao.Endpoint[int, Report] { ep := *annualEndpoint; return &ep }

type link struct {
	URL, Size          string
	LinkFileType, Type struct{ Text string }
}

type catalogRow struct {
	IndexID, DOI, Title, Publisher, Edition, PublicationYear string
	PublicationDate, PublishedDate, RevisedDate              string
	DisplayToPublicDate, LastModifiedDate                    string
	SeriesTitle                                              struct{ Code string }
	NoUsgsAuthors                                            *bool
	Links                                                    []link
}

func (r catalogRow) entry(year int, received model.Instant) (Entry, error) {
	e := Entry{Year: year, IndexID: r.IndexID, DOI: r.DOI, Title: r.Title, Publisher: r.Publisher, Edition: r.Edition,
		PublicationDate: model.Date(r.PublicationDate), PublishedDate: model.Date(r.PublishedDate), RevisedDate: model.Date(r.RevisedDate),
		PublicTime: r.DisplayToPublicDate, ModifiedTime: r.LastModifiedDate, Received: received}
	if e.DOI != "10.3133/"+index(year) || r.PublicationYear != strconv.Itoa(year) || r.SeriesTitle.Code != "MCS" || e.Publisher != "U.S. Geological Survey" ||
		strings.TrimSpace(e.Title) == "" || e.PublicationDate.Validate() != nil || e.PublishedDate.Validate() != nil ||
		e.RevisedDate != "" && (e.RevisedDate.Validate() != nil || e.RevisedDate < e.PublishedDate) {
		return Entry{}, model.ErrData
	}
	if r.NoUsgsAuthors == nil || *r.NoUsgsAuthors || e.resource().Validate() != nil {
		return e, model.ErrNotCovered
	}
	for _, l := range r.Links {
		if l.Type.Text != "Document" || l.LinkFileType.Text != "pdf" {
			continue
		}
		if e.PDFListed || l.URL != documentPath(year) {
			e.PDFListed = false
			e.PDFSize = ""
			return e, model.ErrProtocol
		}
		e.PDFListed, e.PDFSize = true, l.Size
	}
	if !e.PDFListed {
		return e, model.ErrNotCovered
	}
	return e, nil
}

func annual(ctx context.Context, year int, cursor string) (guanchao.Page[Report], error) {
	var page guanchao.Page[Report]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	endpoint := origin + "/pubs-services/publication?q=" + index(year) + "&page_size=5"
	resp, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: endpoint})
	if err != nil {
		return page, err
	}
	at, err := quotereport.Received(resp)
	if err != nil {
		return page, err
	}
	var w struct {
		RecordCount, PageRowStart json.Number
		Records                   []catalogRow
	}
	if strictjson.DecodeExtensible(resp.Body, &w) != nil || w.Records == nil || len(w.Records) > 5 || w.PageRowStart.String() != "0" {
		return page, model.ErrProtocol
	}
	total, err := w.RecordCount.Int64()
	if err != nil || total < int64(len(w.Records)) {
		return page, model.ErrProtocol
	}
	out := &page.Result
	out.Meta = provenance(at)
	fail := func(field string, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, model.Failure{Object: field, Coverage: out.Meta.Coverage, Err: model.NewError(kind, cause)})
	}
	for _, row := range w.Records {
		if row.IndexID != index(year) {
			continue
		}
		if len(out.Records) > 0 {
			return guanchao.Page[Report]{}, model.NewError(model.ErrData, guanchao.ErrKeyConflict)
		}
		e, err := row.entry(year, at)
		if err != nil && e.IndexID == "" {
			return page, err
		}
		r := Report{Entry: e}
		if err == nil {
			r.reference = &e
		} else {
			fail("document", model.ErrNotCovered, err)
		}
		out.Records = []model.Record[Report]{{Value: r}}
	}
	if total > int64(len(w.Records)) {
		fail("catalog", model.ErrNotCovered, guanchao.ErrTruncated)
	}
	out.Completeness = model.Complete
	if len(out.Failures) > 0 {
		out.Completeness = model.Partial
	}
	if len(out.Records) == 0 {
		out.Completeness = model.NotCovered
		if len(out.Failures) > 0 {
			out.Completeness = model.Failed
		}
	}
	return page, nil
}
