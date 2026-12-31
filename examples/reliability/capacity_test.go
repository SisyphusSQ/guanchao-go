package reliability_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	sub "github.com/SisyphusSQ/guanchao-go/v2/subscription"
)

// BenchmarkCapacity 一轮覆盖一个完整负载。单次运行用 -benchtime=1x，多轮用 -count。
// 只对数据范围和资源边界作断言。wall time、并发峰值和分配量取实测，不作跨环境门槛。
func BenchmarkCapacity(b *testing.B) {
	for _, n := range []int{100, 1000, 5000} {
		b.Run(fmt.Sprintf("snapshot/%d", n), func(b *testing.B) { measureQuotes(b, n) })
	}
	for _, n := range []int{10, 100, 500} {
		b.Run(fmt.Sprintf("pages/%d", n), func(b *testing.B) { measurePages(b, n) })
	}
	for _, n := range []int{1, 2, 4, 8, 16} {
		b.Run(fmt.Sprintf("http/%d", n), func(b *testing.B) { measureHTTP(b, n) })
	}
	for _, n := range []int{16, 128, 1024} {
		b.Run(fmt.Sprintf("steady/%d", n), func(b *testing.B) { measureBuffer(b, n, false) })
		b.Run(fmt.Sprintf("paused/%d", n), func(b *testing.B) { measureBuffer(b, n, true) })
	}
}

func rate(b *testing.B, n int, unit string) {
	b.StopTimer()
	b.ReportMetric(float64(n)*float64(b.N)/b.Elapsed().Seconds(), unit+"/s")
}

// 仅在计时区间外测量 Go 堆。差值涵盖整个进程，可能包含运行时缓存。
func liveHeap() int64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

func syntheticMeta() model.Provenance {
	return model.Provenance{Source: source, Method: model.MethodCustom, Origin: model.OriginRaw, Precision: model.PrecisionMillisecond, Coverage: model.Coverage{Market: model.MarketCN}}
}

type quotes struct{ at model.Instant }

func (f quotes) FetchPage(_ context.Context, id model.InstrumentID, _ string) (gc.Page[stock.ReportedQuote], error) {
	price := model.DecimalFromInt(10)
	v := stock.ReportedQuote{ID: id, Symbol: id.Code + ".SZ", Zone: "Asia/Shanghai", Date: "2026-01-05", At: &f.at, Received: f.at,
		Fields: stock.QuoteFields[stock.ReportedValue]{Last: &stock.ReportedValue{Number: &price, Unit: model.UnitCurrency, Currency: model.CurrencyCNY}}}
	return gc.Page[stock.ReportedQuote]{Result: model.Result[stock.ReportedQuote]{Meta: syntheticMeta(), Completeness: model.Complete, Records: []model.Record[stock.ReportedQuote]{{Value: v}}}}, nil
}

func measureQuotes(b *testing.B, n int) {
	ids := make([]model.InstrumentID, n)
	for i := range ids {
		ids[i] = instrument
		ids[i].Code = fmt.Sprintf("%06d", i+1)
	}
	at, err := model.ParseInstant("2026-01-05T10:00:00.000+08:00")
	if err != nil {
		b.Fatal(err)
	}
	env := gc.Server | gc.Scheduled | gc.Offline
	c := gc.NewClient(gc.WithEnvironment(env))
	sel := gc.Selection{Source: source, Method: model.MethodCustom}
	sc := scope
	sc.Granularity = "snapshot"
	if err := gc.RegisterFor(c, stock.ReportedQuoteEndpoint(), source, sel.Method, []gc.Scope{sc}, quotes{at}, env); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	baseline := liveHeap()
	b.ResetTimer()
	for lap := range b.N {
		report, err := stock.QueryReportedBatch(b.Context(), c, sel, ids)
		if err != nil || report.Completeness != model.Complete || len(report.Items) != n {
			b.Fatal(err, report.Completeness, len(report.Items))
		}
		for i, item := range report.Items {
			if item.Quote == nil || item.Quote.ID != ids[i] || item.Quote.Fields.Last == nil {
				b.Fatal("快照遗漏或错位", i)
			}
		}
		if lap == b.N-1 {
			b.StopTimer()
			b.ReportMetric(float64(liveHeap()-baseline), "live-delta-B")
			runtime.KeepAlive(report)
		}
	}
	rate(b, n, "quotes")
}

const rowsPerPage = 100

type pages struct{}

func (pages) FetchPage(_ context.Context, count int, cursor string) (gc.Page[string], error) {
	var page gc.Page[string]
	i := 0
	if cursor != "" {
		var err error
		i, err = strconv.Atoi(cursor)
		if err != nil || i < 1 || i >= count {
			return page, gc.ErrCursor
		}
	}
	records := make([]model.Record[string], rowsPerPage)
	for j := range records {
		records[j].Value = strconv.Itoa(i*rowsPerPage + j)
	}
	if i+1 < count {
		page.Next = strconv.Itoa(i + 1)
	}
	page.Info.Snapshot = "capacity"
	page.Result = model.Result[string]{Meta: syntheticMeta(), Completeness: model.Complete, Records: records}
	return page, nil
}

func measurePages(b *testing.B, n int) {
	env := gc.Server | gc.Scheduled | gc.Offline
	sel := gc.Selection{Source: source, Method: model.MethodCustom}
	c := gc.NewClient(gc.WithEnvironment(env), gc.WithPageLimit(uint(n)))
	if err := gc.RegisterFor(c, endpoint, source, sel.Method, []gc.Scope{scope}, pages{}, env); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	var final int
	var pending gc.Checkpoint
	for lap := range b.N {
		seen := 0
		consume := func(p model.Result[string], next gc.Checkpoint) error {
			for _, r := range p.Records {
				if r.Value != strconv.Itoa(seen) {
					return fmt.Errorf("第 %d 行不连续", seen)
				}
				seen++
			}
			if lap == b.N-1 && seen == (n-1)*rowsPerPage {
				pending = next
			}
			return nil
		}
		r, err := gc.Stream(b.Context(), c, endpoint, sel, n, plan, gc.Checkpoint{}, consume)
		if err != nil || !r.Checkpoint.Progress().Done || seen != n*rowsPerPage {
			b.Fatal("未读完", err, seen)
		}
		raw, err := r.Checkpoint.MarshalBinary()
		if err != nil {
			b.Fatal(err)
		}
		final = len(raw)
	}
	rate(b, n*rowsPerPage, "rows")
	raw, err := pending.MarshalBinary()
	if err != nil {
		b.Fatal(err)
	}
	b.ReportMetric(float64(len(raw)), "pending-B")
	b.ReportMetric(float64(final), "final-B")
}

// 固定每轮请求数和单来源并发槽，观测排队对客户端耗时的影响。
func measureHTTP(b *testing.B, workers int) {
	const total, slots = 160, 4
	var active, peak, sent atomic.Int64
	c := client(b, gc.HTTPConfig{Transport: transport(func(*http.Request) (*http.Response, error) {
		sent.Add(1)
		now := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); now > old && !peak.CompareAndSwap(old, now); old = peak.Load() {
		}
		time.Sleep(time.Millisecond)
		return response(200, "row"), nil
	}), Policy: gc.HTTPPolicy{MaxConcurrent: slots}})
	var latency [total]time.Duration
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		var wg sync.WaitGroup
		for w := range workers {
			wg.Go(func() {
				for j := w; j < total; j += workers {
					start := time.Now()
					err := query(b.Context(), c)
					latency[j] = time.Since(start)
					if err != nil {
						b.Error(err)
						return
					}
				}
			})
		}
		wg.Wait()
	}
	rate(b, total, "requests")
	if active.Load() != 0 || peak.Load() > slots || sent.Load() != int64(total)*int64(b.N) {
		b.Fatal("结束时在途、峰值、实际派发", active.Load(), peak.Load(), sent.Load())
	}
	slices.Sort(latency[:])
	b.ReportMetric(float64(peak.Load()), "inflight-max")
	b.ReportMetric(float64(latency[total/2-1])/1e3, "p50-us")
	b.ReportMetric(float64(latency[total*95/100-1])/1e3, "p95-us")
}

func measureBuffer(b *testing.B, capacity int, paused bool) {
	const events = 8192
	b.ReportAllocs()
	var baseline int64
	if paused {
		baseline = liveHeap()
	}
	b.ResetTimer()
	for lap := range b.N {
		readBuffer(b, capacity, events, paused, lap == b.N-1, baseline)
	}
	if paused {
		rate(b, capacity, "enqueued")
	} else {
		rate(b, events, "consumed")
	}
}

func readBuffer(b *testing.B, capacity, events int, paused, last bool, baseline int64) {
	ctx, cancel := context.WithTimeout(b.Context(), 30*time.Second)
	defer cancel()
	// 正常路径每读完一组才放行下一组，慢路径在会话停止前完全不取。
	ack := make(chan struct{}, 1)
	p := push(b, func(ctx context.Context, q sub.Request) (sub.Connection[int], error) {
		sent := 0
		return sub.Connection[int]{Confirmed: q.IDs, Read: func() (sub.Event[int], error) {
			if sent == events {
				return sub.Event[int]{}, io.EOF
			}
			if !paused && sent > 0 && sent%capacity == 0 {
				select {
				case <-ack:
				case <-ctx.Done():
					return sub.Event[int]{}, ctx.Err()
				}
			}
			sent++
			return event(sent), nil
		}, Close: func() error { return nil }}, nil
	})
	s, _, err := p.Subscribe(ctx, request)
	if err != nil {
		b.Fatal(err)
	}
	buf, err := s.Buffer(capacity)
	if err != nil {
		b.Fatal(err)
	}
	if paused {
		r, err := buf.Wait()
		if !errors.Is(err, sub.ErrSlowConsumer) || int(r.Enqueued) != capacity || r.Pending == nil || r.Pending.Value != capacity+1 || len(buf.Events()) != capacity {
			b.Fatal("满队列未按边界停止", err, r.Enqueued)
		}
		if last {
			b.StopTimer()
			b.ReportMetric(float64(liveHeap()-baseline), "live-delta-B")
			b.StartTimer()
		}
	}
	read := 0
	for e := range buf.Events() {
		read++
		if e.Value != read {
			b.Fatal("事件错序", e.Value, read)
		}
		if !paused && read < events && read%capacity == 0 {
			ack <- struct{}{}
		}
	}
	r, err := buf.Wait()
	if read != int(r.Enqueued) || !paused && (read != events || !errors.Is(err, io.EOF) || r.Pending != nil) {
		b.Fatal(read, r.Enqueued, err)
	}
}
