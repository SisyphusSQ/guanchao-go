// 通过外部 Provider 和内存传输核实批量调用的等待、拒权及取消。所有数据均为合成。
package quota_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
)

const source = "example-directory"

type directory struct{}

func (directory) FetchPage(ctx context.Context, id model.InstrumentID, _ string) (guanchao.Page[string], error) {
	resp, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{
		Method: http.MethodGet, URL: "https://example.invalid/name/" + id.Code, Repeatable: true,
	})
	if err != nil {
		return guanchao.Page[string]{}, err
	}
	return guanchao.Page[string]{Result: model.Result[string]{
		Completeness: model.Complete,
		Meta: model.Provenance{
			Source: source, Method: model.MethodOnline, Origin: model.OriginRaw,
			Precision: model.PrecisionUnknown, Coverage: model.Coverage{Market: id.Market},
		},
		Records: []model.Record[string]{{Value: string(resp.Body)}},
	}}, nil
}

func TestQuota(t *testing.T) {
	// 使用 Go 测试时钟，等待和上下文都按模拟时间推进。
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		transport := providertest.NewRecorder(start,
			providertest.Reply{Status: 429, Header: http.Header{"Retry-After": {"5"}}},
			providertest.Reply{Status: 200, Body: "合成公司"},
			providertest.Reply{Status: 403},
			providertest.Reply{Status: 200, Body: "合成公司"},
		)
		c := guanchao.NewClient(
			guanchao.WithHTTP(guanchao.HTTPConfig{
				Source: source, Origin: "https://example.invalid", Transport: transport,
				Policy: guanchao.HTTPPolicy{RequestTimeout: 20 * time.Second, AttemptTimeout: time.Second, MaxConcurrent: 1, MaxAttempts: 2},
			}),
			guanchao.WithHTTPQuota(source,
				guanchao.HTTPWindow{Requests: 1, Period: 3 * time.Second},
				guanchao.HTTPWindow{Requests: 3, Period: time.Minute},
			),
		)
		id := model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000007"}
		scope := guanchao.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: "instrument"}
		ep := guanchao.NewEndpoint[model.InstrumentID, string]("example.name", func(q model.InstrumentID) (guanchao.Scope, error) {
			return guanchao.Scope{Market: q.Market, Venue: q.Venue, Asset: q.Asset, Granularity: "instrument"}, q.Validate()
		})
		if err := guanchao.Register(c, ep, source, model.MethodOnline, []guanchao.Scope{scope}, directory{}); err != nil {
			t.Fatal(err)
		}
		read := func(ctx context.Context) error {
			r, err := guanchao.Query(ctx, c, ep, guanchao.Selection{Source: source, Method: model.MethodOnline}, id)
			if err == nil && (len(r.Records) != 1 || r.Records[0].Value != "合成公司") {
				return model.ErrData
			}
			return err
		}
		// 第一次收到 429。服务端要求的五秒比本地三秒更长。
		if err := read(t.Context()); err != nil || len(transport.Calls()) != 2 || time.Since(start) != 5*time.Second {
			t.Fatalf("重试结果 %v，发送 %d 次，耗时 %v", err, len(transport.Calls()), time.Since(start))
		}
		// 三秒后首次可再次发送。403 立即终止，且已用掉一分钟内的第三次额度。
		if err := read(t.Context()); !errors.Is(err, model.ErrUnauthorized) || len(transport.Calls()) != 3 || time.Since(start) != 8*time.Second {
			t.Fatalf("拒权结果 %v，发送 %d 次", err, len(transport.Calls()))
		}
		var detail *guanchao.HTTPError
		if err := read(t.Context()); !errors.Is(err, model.ErrRateLimited) || !errors.As(err, &detail) ||
			detail.Attempts != 0 || detail.RetryAfter != 52*time.Second || detail.Exhausted != guanchao.HTTPTimeBudget {
			t.Fatalf("剩余预算 %v，%v", err, detail)
		}
		// 模拟过了 45 秒，下一次还要等七秒。等待中取消不消耗额度。
		time.Sleep(45 * time.Second)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- read(ctx) }()
		synctest.Wait()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) || !errors.Is(err, model.ErrCanceled) || len(transport.Calls()) != 3 {
			t.Fatalf("取消结果 %v，发送 %d 次", err, len(transport.Calls()))
		}
		if err := read(t.Context()); err != nil || len(transport.Calls()) != 4 || time.Since(start) != time.Minute {
			t.Fatalf("窗口恢复 %v，发送 %d 次，耗时 %v", err, len(transport.Calls()), time.Since(start))
		}
	})
}
