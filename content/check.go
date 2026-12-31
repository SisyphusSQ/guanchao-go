package content

import (
	"bytes"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var webMarkup = regexp.MustCompile(`(?i)<(?:html|head|body|form|input|script|title)(?:[\s/>]|$)`)

func (r Resource) check(data []byte, header string, online bool) error {
	if len(data) == 0 {
		return model.NewError(model.ErrData, ErrInterrupted)
	}
	media, params, err := mime.ParseMediaType(header)
	sample := bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
	if media == "text/html" || media == "application/xhtml+xml" ||
		strings.HasPrefix(http.DetectContentType(sample), "text/html") ||
		!bytes.HasPrefix(data, []byte("%PDF-")) && webMarkup.Match(sample) {
		return model.NewError(model.ErrProtocol, ErrHTML)
	}
	if r.ExpectedBytes > 0 && int64(len(data)) != r.ExpectedBytes {
		return model.NewError(model.ErrData, ErrInterrupted)
	}
	if r.Kind == PDF {
		if online && (err != nil || media != "application/pdf") {
			return model.NewError(model.ErrProtocol, ErrMediaType)
		}
		if !validPDF(data) {
			return model.NewError(model.ErrData, ErrInvalidPDF)
		}
		return nil
	}
	if online && (err != nil || media != "text/plain" ||
		params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8")) {
		return model.NewError(model.ErrProtocol, ErrMediaType)
	}
	if len(sample) == 0 || bytes.HasPrefix(sample, []byte("%PDF-")) || !utf8.Valid(data) ||
		!strings.HasPrefix(http.DetectContentType(sample), "text/plain") || bytes.IndexFunc(data, func(r rune) bool {
		return unicode.IsControl(r) && r != '\t' && r != '\n' && r != '\r'
	}) >= 0 {
		return model.NewError(model.ErrData, ErrMediaType)
	}
	return nil
}

// CheckTranscript 校验已明确获权的 UTF-8 纯文本。expectedBytes 为零表示
// 没有独立的原文长度，此时校验成功不能证明原文完整。函数不保存正文。
func CheckTranscript(data []byte, expectedBytes int64) error {
	if expectedBytes < 0 {
		return model.ErrInvalidRequest
	}
	return (Resource{Kind: Transcript, ExpectedBytes: expectedBytes}).check(data, "", false)
}
