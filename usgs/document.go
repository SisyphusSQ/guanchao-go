package usgs

import (
	"bytes"
	"context"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Document 是当前读取的官方 PDF。调用者须关闭流，不将原件、图片或正文写入日志。
// Received 仅为接收时间，不能证明 URL 对应的历史文件自发布以来一直未变。
type Document struct {
	io.ReadCloser `json:"-"`
	Received      model.Instant
	Bytes         int64
}

type payload struct {
	body []byte
	at   model.Instant
}
type documentProvider struct {
	allow func(context.Context, Entry) bool
}

var pdfEndpoint = guanchao.NewEndpoint[Report, payload]("research.minerals_document", func(r Report) (guanchao.Scope, error) {
	if r.reference == nil || *r.reference != r.Entry || !r.PDFListed {
		return guanchao.Scope{}, model.NewError(model.ErrNotCovered, content.ErrUnavailable)
	}
	return pdfScope, nil
})

// OpenPDF 仅用当前书目内经核实的同站 Document。调用方需在 Config 单独配置 AllowPDF。
// 不接收任意 URL 或跨版本替换。目录获取与下载间隔也计入上下文时限。
func OpenPDF(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, r Report) (*Document, error) {
	if sel.Source != Source || sel.Method != model.MethodOnline {
		return nil, model.ErrUnsupported
	}
	result, err := guanchao.Query(ctx, c, pdfEndpoint, sel, r)
	if err != nil {
		return nil, err
	}
	if len(result.Records) != 1 {
		return nil, model.ErrInvalidResult
	}
	item := result.Records[0].Value
	defer clear(item.body)
	stream, err := content.OpenFile(ctx, r.resource(), io.NopCloser(bytes.NewReader(item.body)), documentLimit)
	if err != nil {
		return nil, err
	}
	return &Document{ReadCloser: stream, Received: item.at, Bytes: int64(len(item.body))}, nil
}

func (p documentProvider) fetch(ctx context.Context, r Report, cursor string) (guanchao.Page[payload], error) {
	var page guanchao.Page[payload]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	if !p.allow(ctx, r.Entry) {
		return page, model.NewError(model.ErrUnauthorized, guanchao.ErrPermissionDenied)
	}
	resp, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodGet, URL: documentPath(r.Year)})
	if err != nil {
		return page, err
	}
	if resp.StatusCode != http.StatusOK {
		return page, model.NewError(model.ErrProtocol, content.ErrInterrupted)
	}
	format, _, err := mime.ParseMediaType(resp.ContentType)
	if err != nil || format != "application/pdf" {
		return page, model.NewError(model.ErrProtocol, content.ErrMediaType)
	}
	at, err := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return page, err
	}
	page.Result = model.Result[payload]{Meta: provenance(at), Completeness: model.Complete,
		Records: []model.Record[payload]{{Value: payload{body: resp.Body, at: at}}}}
	return page, nil
}
