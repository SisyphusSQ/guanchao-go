package content_test

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/content"
)

// 自编双流布局，只验证容器和两段的结构，不依赖真实原件。
func TestLinearizedPDF(t *testing.T) {
	header := "%PDF-1.7\r\n%binary\r\n3 0 obj\r<</Linearized 1/L LLLLLL/O 6/E 211/N 2/T TTTTTT>>\rendobj\r"
	first := "4 0 obj\r<</Length 7/Size 7/Type/XRef/W[1 4 2]/Root 5 0 R/Prev PPPPPP>>stream\r\n1234567\r\nendstream\rendobj\rstartxref\r0\r%%EOF\r"
	body := "5 0 obj\r<</Type/Catalog>>\rendobj\r"
	main := "2 0 obj\r<</Length 8/Size 4/Type/XRef/W[1 4 2]/Root 5 0 R/Info 1 0 R>>stream\r\n12345678\r\nendstream\rendobj\r"
	n := func(v int) string { return fmt.Sprintf("%06d", v) }
	prev := len(header) + len(first) + len(body)
	raw := header + first + body + main + "startxref\r" + n(len(header)) + "\r%%EOF\r"
	raw = strings.NewReplacer("LLLLLL", n(len(raw)), "PPPPPP", n(prev), "TTTTTT", n(prev-1)).Replace(raw)
	open := func(s string) error {
		f, err := content.OpenFile(t.Context(), request(content.PDF, "main"), io.NopCloser(strings.NewReader(s)), 1024)
		if f != nil {
			f.Close()
		}
		return err
	}
	if err := open(raw); err != nil {
		t.Fatal(err)
	}
	// 截去首页引用流之后的内容，再接回文件尾，不能当作普通单流。
	truncated := raw[:strings.Index(raw, "startxref")] + raw[strings.LastIndex(raw, "startxref"):]
	if err := open(truncated); !errors.Is(err, content.ErrInvalidPDF) {
		t.Fatal("漏检引用流及正文截断", err)
	}
	for old, sub := range map[string]string{
		"%PDF-1.7":             "%PDF-1.4",
		"/Linearized 1":        "/Linearized 2",
		"/L " + n(len(raw)):    "/L " + n(len(raw)-1),
		"/Prev " + n(prev):     "/Prev " + n(len(header)),
		"/T " + n(prev-1):      "/T " + n(prev-2),
		"/Root 5 0 R/Info":     "/Root 6 0 R/Info",
		"/Info 1 0 R":          "/Prev 00001",
		"/Length 7":            "/Length 6",
		"/Length 8":            "/Length 7",
		"startxref\r0":         "startxref\r1",
		"endobj\rstartxref\r0": "endobj\rstartxref\rX",
	} {
		if err := open(strings.Replace(raw, old, sub, 1)); !errors.Is(err, content.ErrInvalidPDF) {
			t.Fatal(old, err)
		}
	}
}
