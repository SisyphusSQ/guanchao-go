package content_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const source = "own-content"

func TestAccessChoices(t *testing.T) {
	ctx := context.Background()
	var checked, sent, forwarded atomic.Int32
	destination := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		forwarded.Add(1)
	}))
	defer destination.Close()
	file := pdf(false)
	const text = "测试用自编文字"
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		sent.Add(1)
		if req.Header.Get("Authorization") != "private" || req.URL.Query().Get("signature") != "private" {
			t.Error("没有使用目标专属认证")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		switch req.URL.Path {
		case "/single":
			_, _ = w.Write(file)
		case "/jump":
			w.Header().Set("Location", destination.URL+"/private")
			w.WriteHeader(http.StatusFound)
		case "/login":
			// 故意用错误的响应类型掩盖登录页。
			_, _ = io.WriteString(w, "<html><form>private</form></html>")
		case "/partial":
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(file)
		case "/size":
			_, _ = io.WriteString(w, strings.Repeat("p", 1025))
		case "/broken":
			_, _ = w.Write(file[:len(file)-15])
		case "/media":
			w.Header().Set("Content-Type", "application/octet-stream; name=private")
			_, _ = w.Write(file)
		case "/forbidden":
			w.WriteHeader(http.StatusForbidden)
		case "/missing":
			w.WriteHeader(http.StatusGone)
		case "/interrupt":
			w.Header().Set("Content-Length", "1000")
			_, _ = w.Write(file)
		case "/transcript":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, text)
		default:
			t.Error("未授权请求到达服务")
		}
	}))
	defer server.Close()

	c := guanchao.NewClient(guanchao.WithHTTP(guanchao.HTTPConfig{
		Source: source, Origin: server.URL, Transport: server.Client().Transport, MaxResponseBytes: 1024,
		Credentials: func(context.Context, guanchao.HTTPRequest) (http.Header, error) {
			return http.Header{"Authorization": {"private"}}, nil
		},
		Diagnose: func(d guanchao.HTTPDiagnostic) {
			raw, err := json.Marshal(d)
			if err != nil || strings.Contains(fmt.Sprintf("%v %s", d, raw), "private") {
				t.Error("诊断泄露")
			}
		},
	}))
	secret := errors.New("private account")
	authorize := func(_ context.Context, r content.Resource) (content.Target, error) {
		checked.Add(1)
		if r.Origin.ID != request(r.Kind, r.Part).Origin.ID || r.Part == "refused" {
			return content.Target{}, secret
		}
		if r.Part == "external" {
			return content.Target{URL: destination.URL, RequireAuth: true}, nil
		}
		return content.Target{URL: server.URL + "/" + r.Part + "?signature=private", RequireAuth: true}, nil
	}
	if err := content.RegisterRemote(c, source, model.MarketCN, content.PDF, authorize); err != nil {
		t.Fatal(err)
	}
	open := func(r content.Resource) (io.ReadCloser, error) { return content.OpenRemote(ctx, c, source, r) }
	pdfRequest := request(content.PDF, "single")
	if link, err := pdfRequest.Link(); err != nil || link != pdfRequest.Origin.URL {
		t.Fatal(err)
	}
	metadata := pdfRequest
	metadata.Origin.URL = ""
	if _, err := metadata.Link(); !errors.Is(err, content.ErrUnavailable) {
		t.Fatal(err)
	}
	future := pdfRequest
	future.AsOf = future.AsOf.AddDate(0, 0, -1)
	if _, err := open(future); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
	transcript := request(content.Transcript, "transcript")
	if _, err := open(transcript); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	if checked.Load() != 0 || sent.Load() != 0 {
		t.Fatal("未选直取或路径不符时请求了原文")
	}
	if err := content.RegisterRemote(c, source, model.MarketCN, content.Transcript, authorize); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		r    content.Resource
		data []byte
	}{{pdfRequest, file}, {transcript, []byte(text)}} {
		doc, err := open(tc.r)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(doc)
		if err != nil || doc.Close() != nil || !bytes.Equal(got, tc.data) {
			t.Fatal("直取交付不一致")
		}
	}
	for _, tc := range []struct {
		part string
		want error
	}{
		{"refused", model.ErrUnauthorized}, {"external", model.ErrInvalidRequest}, {"jump", content.ErrRedirect},
		{"forbidden", model.ErrUnauthorized}, {"missing", content.ErrUnavailable}, {"media", content.ErrMediaType},
		{"partial", content.ErrInterrupted}, {"login", content.ErrHTML}, {"size", content.ErrTooLarge},
		{"broken", content.ErrInvalidPDF}, {"interrupt", content.ErrInterrupted},
	} {
		t.Run(tc.part, func(t *testing.T) {
			before := sent.Load()
			doc, err := open(request(content.PDF, tc.part))
			if doc != nil || !errors.Is(err, tc.want) || errors.Is(err, secret) || strings.Contains(fmt.Sprintf("%#v %+v", err, err), "private") {
				t.Fatal("分类、隐私或返回流错误")
			}
			if tc.part == "size" && (!errors.Is(err, guanchao.ErrHTTPResponseTooLarge) || !errors.Is(err, model.ErrProtocol)) {
				t.Fatal(err)
			}
			expected := int32(1)
			if tc.part == "refused" || tc.part == "external" {
				expected = 0
			}
			if sent.Load()-before != expected || forwarded.Load() != 0 {
				t.Fatal("发送次数不符或跳转被跟随")
			}
		})
	}
}

func TestRemoteCancel(t *testing.T) {
	reading := make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "private")
		w.(http.Flusher).Flush()
		close(reading)
		select {
		case <-time.After(5 * time.Second):
		case <-req.Context().Done():
		}
	}))
	defer server.Close()
	defer cancel()
	c := guanchao.NewClient(guanchao.WithHTTP(guanchao.HTTPConfig{Source: source, Origin: server.URL, Transport: server.Client().Transport}))
	if err := content.RegisterRemote(c, source, model.MarketCN, content.Transcript, func(context.Context, content.Resource) (content.Target, error) {
		return content.Target{URL: server.URL}, nil
	}); err != nil {
		t.Fatal(err)
	}
	go func() {
		select {
		case <-reading:
			cancel()
		case <-ctx.Done():
		}
	}()
	doc, err := content.OpenRemote(ctx, c, source, request(content.Transcript, "t"))
	if doc != nil || !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestRemoteAuthorizationErrors(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	private := errors.New("private-address")
	c := guanchao.NewClient()
	approve := func(context.Context, content.Resource) (content.Target, error) {
		cancel()
		return content.Target{URL: "https://example.invalid/private-address"}, errors.Join(model.ErrUnauthorized, model.ErrRateLimited, private)
	}
	if err := content.RegisterRemote(c, source, model.MarketCN, content.PDF, approve); err != nil {
		t.Fatal(err)
	}
	doc, err := content.OpenRemote(ctx, c, source, request(content.PDF, "one"))
	if doc != nil || !errors.Is(err, context.Canceled) || !errors.Is(err, model.ErrUnauthorized) ||
		!errors.Is(err, model.ErrRateLimited) || errors.Is(err, private) {
		t.Fatal(err)
	}
}
