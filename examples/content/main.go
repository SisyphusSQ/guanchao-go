// 用自编节目文字稿分别演示查链接、读自备文件、请求自有 TLS 服务。
package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func consume(doc io.ReadCloser, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	defer doc.Close()
	return io.Copy(io.Discard, doc)
}

func run() error {
	const text = "自编节目样例"
	r := content.Resource{
		Origin: content.Origin{
			ID:        content.ID{Namespace: "demo", Value: "show", Version: "1"},
			Publisher: "示例栏目", URL: "https://example.invalid/show",
			Published: model.Publication{Day: "2025-07-06", Zone: "Asia/Shanghai"},
		},
		Market: model.MarketCN, Kind: content.Transcript, Part: "zh",
		AsOf: time.Date(2025, 7, 7, 0, 0, 0, 0, time.UTC), ExpectedBytes: int64(len(text)),
	}
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, text)
	}))
	defer server.Close()
	const source = "own-server"
	const use = guanchao.Server | guanchao.Scheduled
	client := guanchao.NewClient(guanchao.WithEnvironment(use), guanchao.WithHTTP(guanchao.HTTPConfig{
		Source: source, Origin: server.URL, Transport: server.Client().Transport, MaxResponseBytes: 4096,
	}))
	authorize := func(ctx context.Context, q content.Resource) (content.Target, error) {
		// 自有服务只开放这份自编材料。实际接入须核实当前账号的逐件权限。
		if q.Market != r.Market || q.Kind != r.Kind || q.Origin.ID != r.Origin.ID || q.Part != r.Part {
			return content.Target{}, model.ErrUnauthorized
		}
		return content.Target{URL: server.URL + "/show/1/zh"}, nil
	}
	if err := content.RegisterRemoteFor(client, source, r.Market, r.Kind, authorize, use); err != nil {
		return err
	}
	if _, err := r.Link(); err != nil {
		return err
	}
	fmt.Println("取得链接，正文请求数", requests.Load())

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	file := io.NopCloser(strings.NewReader(text))
	n, err := consume(content.OpenFile(ctx, r, file, 4096))
	if err != nil {
		return err
	}
	fmt.Println("自备文件字节数", n, "正文请求数", requests.Load())

	n, err = consume(content.OpenRemote(ctx, client, source, r))
	if err != nil {
		return err
	}
	fmt.Println("自有服务字节数", n, "正文请求数", requests.Load())
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
