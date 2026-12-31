package disclosure_test

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/disclosure"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestDocumentSourceVersion(t *testing.T) {
	a, b := entry("one", "A"), entry("two", "B")
	a.Canonical = content.ID{Namespace: "issuerA", Value: "joint", Version: "1"}
	b.Canonical = a.Canonical
	stamp, _ := model.ParseInstant("2025-06-02T08:00:00+08:00")
	b.Origin.Published.At = &stamp
	idx := open(t, archive("one", a), archive("two", b))
	items, err := idx.Notices(t.Context(), query)
	if err != nil || len(items.Records) != 1 {
		t.Fatal(items, err)
	}
	it := items.Records[0].Value
	const text = "自编公告正文"
	q := disclosure.DocumentRequest{Source: b.Origin.ID, Kind: content.Transcript, Part: "body", ExpectedBytes: int64(len(text)), AsOf: a.Origin.Published.At.Time()}
	if _, err := it.Resource(q); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(err)
	}
	q.AsOf = asOf
	r, err := it.Resource(q)
	if err != nil || r.Origin.ID != b.Origin.ID || r.Origin.Published.At == it.Sources[1].Origin.Published.At {
		t.Fatal(r, err)
	}
	doc, err := content.OpenFile(t.Context(), r, io.NopCloser(strings.NewReader(text)), 1024)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(doc)
	if err != nil || doc.Close() != nil || string(got) != text {
		t.Fatal("自编公告读取失败")
	}
	q.Source.Version = "2"
	if _, err := it.Resource(q); !errors.Is(err, content.ErrUnavailable) {
		t.Fatal(err)
	}
	q.Source = a.Canonical
	if _, err := it.Resource(q); !errors.Is(err, content.ErrUnavailable) {
		t.Fatal(err)
	}
	q.Source = a.Origin.ID
	q.Part = "https://example.invalid/?sig=private"
	if _, err := it.Resource(q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	if link, err := r.Link(); err != nil || link != b.Origin.URL {
		t.Fatal("原始目录发生变化")
	}
}
