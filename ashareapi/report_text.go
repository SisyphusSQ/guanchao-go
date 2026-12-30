package ashareapi

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/content"
	"github.com/SisyphusSQ/guanchao-go/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// ReportTextQuery 只用于本人已确认阅读权的一个来源编号。
// ExpectedBytes 为另有依据的文字字节数，未知填零。标的不随 id 请求发送。
type ReportTextQuery struct {
	ReportSubject
	ID            string
	ExpectedBytes int64
}

// TextQuery 按本条目录的原始请求范围和来源编号构造阅读请求。
func (v ReportItem) TextQuery() ReportTextQuery {
	return ReportTextQuery{ReportSubject: v.ReportSubject, ID: v.ID}
}

func (q ReportTextQuery) describe() (guanchao.Scope, error) {
	if !validReportID(q.ID) || q.ExpectedBytes < 0 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return q.scope()
}

// ReportText 的标的和 ID 均为请求身份。未证明响应回显与报告版本。
// 正文不写入 JSON，需从当前结果显式读取。
type ReportText struct {
	AccountDelivery
	ReportSubject
	ID    string
	Bytes int
	text  string
}

// Text 仅读取本次已获权并通过内容格式检查的来源文字。不得解释为原始附件。
func (v ReportText) Text() (string, error) {
	if v.text == "" {
		return "", model.NewError(model.ErrNotCovered, content.ErrUnavailable)
	}
	return v.text, nil
}

// String 不输出正文。
func (ReportText) String() string { return "ashareapi.ReportText" }

// GoString 不展开请求标识和正文。
func (v ReportText) GoString() string { return v.String() }

// UnmarshalJSON 只读元数据，清除上一件获权文字。
func (v *ReportText) UnmarshalJSON(raw []byte) error {
	*v = ReportText{}
	type fields ReportText
	var next fields
	if err := json.Unmarshal(raw, &next); err != nil {
		return err
	}
	*v = ReportText(next)
	return nil
}

var reportTextEP = guanchao.NewEndpoint[ReportTextQuery, ReportText]("research.reported_text", ReportTextQuery.describe)

// ReportTextEndpoint 逐篇获取来源返回的 Markdown，不能证明它与某一版 PDF 一致。
func ReportTextEndpoint() *guanchao.Endpoint[ReportTextQuery, ReportText] {
	ep := *reportTextEP
	return &ep
}

func (a *account) registerReportTexts(c *guanchao.Client) error {
	return guanchao.RegisterFor(c, ReportTextEndpoint(), Source, model.MethodOnline, reportScopes(), builtin.Bind(Source, model.MethodOnline, a.reportText), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

func (a *account) reportText(ctx context.Context, q ReportTextQuery, cursor string) (guanchao.Page[ReportText], error) {
	var page guanchao.Page[ReportText]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	raw, err := a.read(ctx, "report", url.Values{"id": {q.ID}})
	if err != nil {
		return page, err
	}
	out := &page.Result
	out.Meta = reportMeta(raw)
	fail := func(object string, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, q.failure(out.Meta.Coverage, object, kind, cause))
	}
	if raw.limited() {
		fail("rate", model.ErrRateLimited, nil)
	}
	var text string
	switch {
	case json.Unmarshal(raw.Data, &text) != nil:
		fail("text", model.ErrProtocol, nil)
	case strings.TrimSpace(text) == "":
		fail("text", model.ErrNotCovered, content.ErrUnavailable)
	default:
		if err := content.CheckTranscript([]byte(text), q.ExpectedBytes); err != nil {
			fail("text", failureKind(err), err)
		} else {
			fail("version", model.ErrNotCovered, ErrReportVersion)
			row := ReportText{ReportSubject: q.ReportSubject, ID: q.ID, AccountDelivery: raw.AccountDelivery, Bytes: len(text), text: text}
			out.Records = []model.Record[ReportText]{{Value: row}}
		}
	}
	out.Completeness = model.Partial
	if len(out.Records) == 0 {
		out.Completeness = model.Failed
	}
	return page, nil
}
