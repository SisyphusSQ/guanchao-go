package content_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func request(kind content.Kind, part string) content.Resource {
	return content.Resource{
		Origin: content.Origin{
			ID: content.ID{Namespace: "desk", Value: "a", Version: "2"}, Publisher: "示例",
			URL: "https://example.invalid/notice?id=123", Published: model.Publication{Day: "2025-07-06", Zone: "Asia/Shanghai"},
		},
		Market: model.MarketCN, Kind: kind, Part: part, AsOf: time.Date(2025, 7, 7, 0, 0, 0, 0, time.UTC),
	}
}

// 自编空白单页。交叉引用表和交叉引用流共用这三个间接对象。
func pdf(stream bool) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	var offsets []int
	for i, dict := range []string{
		"<</Type/Catalog/Pages 2 0 R>>",
		"<</Type/Pages/Count 1/Kids [3 0 R]>>",
		"<</Type/Page/Parent 2 0 R/MediaBox [0 0 600 800]/Resources <<>>>>",
	} {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, dict)
	}
	at := b.Len()
	if stream {
		b.WriteString("4 0 obj\n<</Type/XRef/Size 5/Root 1 0 R/W [1 4 2]/Length 35>>\nstream\n")
		b.Write([]byte{0, 0, 0, 0, 0, 255, 255})
		for _, n := range append(offsets, at) {
			b.WriteByte(1)
			b.Write(binary.BigEndian.AppendUint32(nil, uint32(n)))
			b.Write([]byte{0, 0})
		}
		b.WriteString("\nendstream\nendobj\n")
	} else {
		b.WriteString("xref\n0 4\n0000000000 65535 f \n")
		for _, n := range offsets {
			fmt.Fprintf(&b, "%010d 00000 n \n", n)
		}
		b.WriteString("trailer\n<</Root 1 0 R/Size 4>>\n")
	}
	fmt.Fprintf(&b, "startxref\n%d\n%%%%EOF\n", at)
	return b.Bytes()
}

type input struct {
	io.Reader
	closes int
}

func (f *input) Close() error { f.closes++; return nil }

func TestFiles(t *testing.T) {
	ctx := context.Background()
	r := request(content.PDF, "main")
	for _, data := range [][]byte{pdf(false), pdf(true)} {
		f := &input{Reader: bytes.NewReader(data)}
		doc, err := content.OpenFile(ctx, r, f, int64(len(data)))
		if err != nil || f.closes != 1 {
			t.Fatal(err, f.closes)
		}
		got, err := io.ReadAll(doc)
		if err != nil || !bytes.Equal(got, data) || doc.Close() != nil {
			t.Fatal("原件消费失败")
		}
		if _, err := doc.Read(make([]byte, 1)); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatal(err)
		}
	}
	data := pdf(false)
	for i, bad := range [][]byte{
		data[1:], data[:len(data)-4],
		bytes.Replace(data, []byte("/Count 1"), nil, 1),              // 保留头尾，删掉中间一段。
		bytes.Replace(data, []byte("2 0 obj"), []byte("7 0 obj"), 1), // 偏移仍正确，对象已损坏。
		bytes.Replace(data, []byte("/Root 1"), []byte("/Root 2"), 1),
		bytes.Replace(pdf(true), []byte("/Length 35"), []byte("/Length 34"), 1),
	} {
		f := &input{Reader: bytes.NewReader(bad)}
		if doc, err := content.OpenFile(ctx, r, f, 1024); doc != nil || !errors.Is(err, content.ErrInvalidPDF) || f.closes != 1 {
			t.Fatal(i, err, f.closes)
		}
	}
	f := &input{Reader: bytes.NewReader(data)}
	if _, err := content.OpenFile(ctx, r, f, 5); !errors.Is(err, content.ErrTooLarge) || f.closes != 1 {
		t.Fatal(err, f.closes)
	}
	r.ExpectedBytes = int64(len(data) + 1)
	if _, err := content.OpenFile(ctx, r, io.NopCloser(bytes.NewReader(data)), 1024); !errors.Is(err, content.ErrInterrupted) {
		t.Fatal(err)
	}
}

func TestTranscriptAndPrivacy(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := request(content.Transcript, "zh")
	const text = "自编 private 台词"
	open := func(s string) (io.ReadCloser, error) {
		return content.OpenFile(ctx, r, io.NopCloser(strings.NewReader(s)), 1024)
	}
	for _, v := range []string{"\x00\xff", string(pdf(false)), "\xff", strings.Repeat("x", 600) + "\x00"} {
		if _, err := open(v); !errors.Is(err, content.ErrMediaType) {
			t.Fatal(err)
		}
	}
	if _, err := open("\ufeff<div><form>private</form></div>"); !errors.Is(err, content.ErrHTML) {
		t.Fatal(err)
	}
	doc, err := open(text)
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	for _, v := range []any{doc, content.Target{URL: "https://example.invalid/?sig=private", RequireAuth: true}} {
		b, err := json.Marshal(v)
		if err != nil || strings.Contains(fmt.Sprintf("%v %#v %s", v, v, b), "private") {
			t.Fatal("输出包含敏感内容")
		}
	}
	cancel()
	if _, err := doc.Read(make([]byte, 2)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestFileCancelAndReadFailure(t *testing.T) {
	for _, canceled := range []bool{true, false} {
		ctx, cancel := context.WithCancel(context.Background())
		reader, writer := io.Pipe()
		result := make(chan error, 1)
		go func() {
			_, err := content.OpenFile(ctx, request(content.Transcript, "zh"), reader, 1024)
			result <- err
		}()
		// 写成功才取消，保证读端已进入读取流程。
		if _, err := writer.Write([]byte("private")); err != nil {
			cancel()
			t.Fatal(err)
		}
		raw := errors.New("private path")
		want := content.ErrInterrupted
		if canceled {
			cancel()
			want = context.Canceled
		} else {
			_ = writer.CloseWithError(raw)
		}
		select {
		case err := <-result:
			cancel()
			if !errors.Is(err, want) || errors.Is(err, raw) || strings.Contains(err.Error(), "private") {
				t.Fatal("错误分类或脱敏不符")
			}
		case <-time.After(3 * time.Second):
			cancel()
			_ = writer.Close()
			t.Fatal("未解除阻塞")
		}
	}
}
