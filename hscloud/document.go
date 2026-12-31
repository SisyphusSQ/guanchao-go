package hscloud

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// DocumentRequest 将目录原行与另行核实的可见版次及分件绑定。Resource 的渠道
// 须为 hscloud，编号为 url_id。PID、最后修改时间和下载地址都不能用作版次。
type DocumentRequest struct {
	Reference
	Resource content.Resource
}

func (q DocumentRequest) scope(kind content.Kind) (gc.Scope, error) {
	r := q.Resource
	if !q.Reference.valid() || r.Market != q.Stock.Market || r.Kind != kind || r.Origin.ID.Namespace != Source || r.Origin.ID.Value != q.URLID || r.AsOf.IsZero() {
		return gc.Scope{}, model.ErrInvalidRequest
	}
	if err := r.Validate(); err != nil {
		return gc.Scope{}, err
	}
	return scope(q.Stock.Venue, "event"), nil
}

// Selection 保留用户请求的身份。896 未承诺响应回显这些值，必须另核对应关系。
type Selection struct {
	Reference
	ID            content.ID
	Part          string
	ExpectedBytes int64
}

func (q DocumentRequest) selection() Selection {
	return Selection{q.Reference, q.Resource.Origin.ID, q.Resource.Part, q.Resource.ExpectedBytes}
}

func one[T any](ctx context.Context, p provider, q DocumentRequest, product Product, cursor string, r *model.Result[T]) (map[string]string, error) {
	if cursor != "" {
		return nil, gc.ErrCursor
	}
	v := url.Values{"url_id": {q.URLID}}
	if product == Locations {
		v.Set("tname", q.Table)
	}
	rows, err := p.read(ctx, product, q.Reference, &q.Resource, v, &r.Meta)
	if err != nil {
		return nil, err
	}
	switch len(rows) {
	case 0:
		missing(r, "document", model.ErrNotCovered, content.ErrUnavailable)
		return nil, nil
	case 1:
		if rows[0] == nil {
			return nil, model.ErrProtocol
		}
		return rows[0], nil
	default:
		return nil, model.NewError(model.ErrData, gc.ErrKeyConflict)
	}
}

// Text 是单篇文字的检查结果。正文仅在本次响应中可用。
type Text struct {
	Selection
	Bytes int
	body  string
}

func (Text) String() string     { return "hscloud.Text" }
func (t Text) GoString() string { return t.String() }

// UnmarshalJSON 只回读记录信息，不保留上一件材料的正文。
func (t *Text) UnmarshalJSON(data []byte) error {
	*t = Text{}
	type metadata Text
	return json.Unmarshal(data, (*metadata)(t))
}

// Read 读取本次响应通过检查的正文，不触发新请求。
func (t Text) Read() (string, error) {
	if t.body == "" {
		return "", content.ErrUnavailable
	}
	return t.body, nil
}

// TextEndpoint 按 url_id 向已获权的正文产品请求一篇文字。
func TextEndpoint() *gc.Endpoint[DocumentRequest, Text] { ep := *textEP; return &ep }

var textEP = gc.NewEndpoint[DocumentRequest, Text]("disclosure.reported_text", func(q DocumentRequest) (gc.Scope, error) { return q.scope(content.Transcript) })

func (p provider) text(ctx context.Context, q DocumentRequest, cursor string) (gc.Page[Text], error) {
	var page gc.Page[Text]
	r := &page.Result
	row, err := one(ctx, p, q, Texts, cursor, r)
	if err != nil || row == nil {
		return page, err
	}
	body, ok := row["content"]
	if !ok {
		return gc.Page[Text]{}, model.ErrProtocol
	}
	if body == "" {
		missing(r, "content", model.ErrNotCovered, content.ErrUnavailable)
		return page, nil
	}
	if err := content.CheckTranscript([]byte(body), q.Resource.ExpectedBytes); err != nil {
		missing(r, "content", model.ErrData, err)
		return page, nil
	}
	r.Records = []model.Record[Text]{{Value: Text{q.selection(), len(body), body}}}
	missing(r, "version", model.ErrNotCovered, nil)
	if q.Resource.ExpectedBytes == 0 {
		missing(r, "length", model.ErrNotCovered, nil)
	}
	return page, nil
}

// File 是受控文件目标的元数据。四个字符串均按原报保留，单位、时间格式、
// 时区与校验算法须依据持有人的文件契约解释。
type File struct {
	Selection
	ExpirationTime, LastModified, HashCode, FileLength string
}

// Location 只序列化文件元数据，不包含临时直取地址。
type Location struct {
	File
	ticket *ticket
}

type ticket struct {
	file File
	url  string
}

func (Location) String() string     { return "hscloud.Location" }
func (l Location) GoString() string { return l.String() }

// UnmarshalJSON 回读元数据时清除前次响应的目标。
func (l *Location) UnmarshalJSON(data []byte) error {
	*l = Location{}
	return json.Unmarshal(data, &l.File)
}

// Target 供 content.Authorize 逐件核准时使用。trustedOrigin 必须由持有人独立
// 确认，形如 https://files.example.org。verify 复核载明的分件、版次、时效和
// 账户权益。拒绝变更的身份或元数据。不下载、不附带平台令牌。
func (l Location) Target(r content.Resource, trustedOrigin string, verify func(File) bool) (content.Target, error) {
	if err := r.Validate(); err != nil {
		return content.Target{}, err
	}
	if l.ticket == nil || l.File != l.ticket.file || r.Market != l.Stock.Market || r.Kind != content.PDF ||
		r.Origin.ID != l.ID || r.Part != l.Part || r.ExpectedBytes != l.ExpectedBytes || r.AsOf.IsZero() || verify == nil {
		return content.Target{}, model.ErrUnauthorized
	}
	u, err := url.Parse(l.ticket.url)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || trustedOrigin != "https://"+u.Host || !verify(l.File) {
		return content.Target{}, model.ErrUnauthorized
	}
	return content.Target{URL: l.ticket.url}, nil
}

// LocationEndpoint 只请求指定 tname 和 url_id 的直取元数据，不下载文件。
func LocationEndpoint() *gc.Endpoint[DocumentRequest, Location] { ep := *locationEP; return &ep }

var locationEP = gc.NewEndpoint[DocumentRequest, Location]("disclosure.reported_location", func(q DocumentRequest) (gc.Scope, error) { return q.scope(content.PDF) })

func (p provider) location(ctx context.Context, q DocumentRequest, cursor string) (gc.Page[Location], error) {
	var page gc.Page[Location]
	r := &page.Result
	row, err := one(ctx, p, q, Locations, cursor, r)
	if err != nil || row == nil {
		return page, err
	}
	link, ok := row["download_url"]
	if !ok {
		return gc.Page[Location]{}, model.ErrProtocol
	}
	if strings.TrimSpace(link) == "" {
		missing(r, "download_url", model.ErrNotCovered, content.ErrUnavailable)
		return page, nil
	}
	f := File{Selection: q.selection(), ExpirationTime: row["expirationtime"], LastModified: row["lastmodified"], HashCode: row["hashcode"], FileLength: row["filelength"]}
	l := Location{f, &ticket{f, link}}
	r.Records = []model.Record[Location]{{Value: l}}
	missing(r, "version", model.ErrNotCovered, nil)
	if f.ExpirationTime == "" || f.LastModified == "" || f.HashCode == "" || f.FileLength == "" {
		missing(r, "metadata", model.ErrNotCovered, nil)
	}
	return page, nil
}
