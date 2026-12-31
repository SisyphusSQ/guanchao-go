package ashareapi

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"unicode"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// NoticeDetails 是付费单条公告详情，可与列表独立注册，不包含跨站下载权。
const NoticeDetails Product = "notice_details"

// NoticeDetailQuery 指定同一来源目录中已核对的证券与原始编号。
// RawUpdateTime 非空时核对详情是否仍对应该更新时间。ExpectedBytes 是已核正文的
// UTF-8 字节数，零表示未提供。更新时间和长度都不能单独证明具体文件版本。
type NoticeDetailQuery struct {
	Stock         model.InstrumentID
	ID            string
	RawUpdateTime string
	ExpectedBytes int64
}

// DetailQuery 从原报条目保留请求身份和更新时间，不保留可能带签名的地址。
func (n NoticeItem) DetailQuery() NoticeDetailQuery {
	return NoticeDetailQuery{Stock: n.Stock, ID: n.ID, RawUpdateTime: n.RawUpdateTime}
}

// NoticeDetail 仅序列化请求身份、响应回显、字节统计与链接存在证据。
// 来源未核实具体版本和完整性时仍会返回缺口。没有链接不代表没有附件。
type NoticeDetail struct {
	AccountDelivery
	Stock                 model.InstrumentID
	ID                    string
	IDEchoed, StockEchoed bool
	RawUpdateTime         string
	TextBytes             int
	HasLink               bool
	text                  string
}

// String 避免输出公告原文。
func (NoticeDetail) String() string { return "ashareapi.NoticeDetail" }

// GoString 避免调试输出泄露原文。
func (d NoticeDetail) GoString() string { return d.String() }

// UnmarshalJSON 仅恢复元数据。即使复用已有变量，也不能保留此前取得的正文。
func (d *NoticeDetail) UnmarshalJSON(raw []byte) error {
	*d = NoticeDetail{}
	type metadata NoticeDetail
	var next metadata
	if err := json.Unmarshal(raw, &next); err != nil {
		return err
	}
	*d = NoticeDetail(next)
	return nil
}

// Text 仅读取本次响应中通过格式和已知长度校验的纯文本。
// JSON 回读、只有链接或正文校验未通过时均不可用，不触发网络请求。
func (d NoticeDetail) Text() (string, error) {
	if d.text == "" {
		return "", model.NewError(model.ErrNotCovered, content.ErrUnavailable)
	}
	return d.text, nil
}

var noticeDetailEndpoint = guanchao.NewEndpoint[NoticeDetailQuery, NoticeDetail]("disclosure.reported_detail", func(q NoticeDetailQuery) (guanchao.Scope, error) {
	if !ashare.InSHSZRange(q.Stock) {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	if q.ID == "" || strings.TrimSpace(q.ID) != q.ID || strings.ContainsAny(q.ID, "?#") || strings.Contains(q.ID, "://") || strings.IndexFunc(q.ID, unicode.IsControl) >= 0 ||
		q.ExpectedBytes < 0 || q.RawUpdateTime != "" && !noticeTime(q.RawUpdateTime) {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return newsScope, nil
})

// NoticeDetailEndpoint 逐条读取详情。不根据链接或目录权限推断原件访问权。
func NoticeDetailEndpoint() *guanchao.Endpoint[NoticeDetailQuery, NoticeDetail] {
	ep := *noticeDetailEndpoint
	return &ep
}

func (a *account) registerNoticeDetails(c *guanchao.Client) error {
	return guanchao.RegisterFor(c, NoticeDetailEndpoint(), Source, model.MethodOnline, []guanchao.Scope{newsScope},
		builtin.Bind(Source, model.MethodOnline, a.noticeDetail), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func (a *account) noticeDetail(ctx context.Context, q NoticeDetailQuery, cursor string) (guanchao.Page[NoticeDetail], error) {
	var page guanchao.Page[NoticeDetail]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	raw, err := a.read(ctx, "notice", url.Values{"id": {q.ID}})
	if err != nil {
		return page, err
	}
	out := &page.Result
	out.Meta = model.Provenance{Source: Source, Method: model.MethodOnline, Coverage: model.Coverage{Market: model.MarketCN},
		Origin: model.OriginRaw, Precision: model.PrecisionUnknown, Collected: &raw.Received}
	fail := func(object string, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, model.Failure{Instrument: &q.Stock, Object: object, Coverage: out.Meta.Coverage, Err: model.NewError(kind, cause)})
	}
	if raw.limited() {
		fail("rate", model.ErrRateLimited, nil)
	}
	var wire struct {
		ID, Symbol string
		Text, URL  json.RawMessage
		Update     string `json:"update_time"`
	}
	if json.Unmarshal(raw.Data, &wire) != nil || wire.ID != "" && wire.ID != q.ID || wire.Symbol != "" && wire.Symbol != stockCode(q.Stock) || wire.Update != "" && !noticeTime(wire.Update) {
		fail("identity", model.ErrProtocol, nil)
		out.Completeness = model.Failed
		return page, nil
	}
	var text, link string
	if len(wire.Text) == 0 && len(wire.URL) == 0 || len(wire.Text) > 0 && json.Unmarshal(wire.Text, &text) != nil || len(wire.URL) > 0 && json.Unmarshal(wire.URL, &link) != nil {
		fail("detail", model.ErrProtocol, nil)
		out.Completeness = model.Failed
		return page, nil
	}
	if q.RawUpdateTime != "" && wire.Update != "" && q.RawUpdateTime != wire.Update {
		fail("version", model.ErrData, guanchao.ErrSnapshotChanged)
		out.Completeness = model.Failed
		return page, nil
	}
	v := NoticeDetail{AccountDelivery: raw.AccountDelivery, Stock: q.Stock, ID: q.ID, IDEchoed: wire.ID != "", StockEchoed: wire.Symbol != "",
		RawUpdateTime: wire.Update, HasLink: strings.TrimSpace(link) != ""}
	if !v.IDEchoed || !v.StockEchoed {
		fail("identity", model.ErrNotCovered, nil)
	}
	// 详情样例未承诺源版本编号。即使时间和字节数相符也不将其充作版本。
	fail("version", model.ErrNotCovered, nil)
	if text == "" {
		fail("text", model.ErrNotCovered, content.ErrUnavailable)
	} else {
		if err := checkText(wire.Text, text, q.ExpectedBytes); err != nil {
			fail("text", failureKind(err), err)
		} else {
			v.text = text
			v.TextBytes = len(text)
			if q.ExpectedBytes == 0 {
				fail("length", model.ErrNotCovered, nil)
			}
		}
	}
	out.Records = []model.Record[NoticeDetail]{{Value: v}}
	out.Completeness = model.Partial
	return page, nil
}
