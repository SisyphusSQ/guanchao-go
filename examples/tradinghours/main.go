// 本示例只在显式获权后启动单次连续观察。只输出统计，不保存凭据、握手地址或原始消息。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/subscription"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow/realtime"
)

func main() {
	listen := flag.Bool("listen", false, "确认本人使用及示例证券权限，进行真实推送观察")
	server := flag.Bool("server", false, "在本人获准的服务器运行")
	depth := flag.Bool("depth", false, "确认深度权益，改为五档")
	north := flag.Bool("north", false, "核实北市权益及证券后增加 920000.BJ")
	length := flag.Duration("duration", 0, "一次观察的总时长，须显式给出")
	reconnects := flag.Int("reconnects", 0, "本人账户允许的额外重连总数")
	flag.Parse()
	if !*listen {
		fmt.Println("未连接。请先阅读 docs/trading-hours.md 并确认实际权限。")
		return
	}
	if *length <= 0 || *reconnects < 0 {
		fmt.Fprintln(os.Stderr, "时长必须为正，重连次数不能为负")
		os.Exit(2)
	}
	parent, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	ctx, cancel := context.WithTimeout(parent, *length)
	q := request(*server, *depth, *north)
	policy := subscription.Recovery{Reconnects: *reconnects, Backoff: time.Second, MaxBackoff: 30 * time.Second}
	err := observe(ctx, q, policy, os.Getenv("TICKFLOW_API_KEY"), os.Stdout)
	cancel()
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "观察终止，检查末行及缺口", model.ErrorKinds(err))
		os.Exit(1)
	}
}

func request(server, depth, north bool) subscription.Request {
	q := subscription.Request{
		Source: "tickflow", Topic: subscription.Quotes, Environment: guanchao.Local, Use: admission.PersonalResearch,
		IDs: []model.InstrumentID{
			{Market: "CN", Venue: "XSHG", Asset: "stock", Code: "600000"},
			{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000001"},
		},
	}
	if north {
		q.IDs = append(q.IDs, model.InstrumentID{Market: "CN", Venue: "BJSE", Asset: "stock", Code: "920000"})
	}
	if server {
		q.Environment = guanchao.Server
	}
	if depth {
		q.Topic = subscription.OrderBook
	}
	return q
}

type resources struct {
	At         time.Time
	Goroutines int
	HeapBytes  uint64
}

func snapshot() resources {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return resources{time.Now().UTC(), runtime.NumGoroutine(), m.HeapAlloc}
}

func version() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, m := range info.Deps {
			if m.Path == "github.com/SisyphusSQ/guanchao-go/v2" && m.Replace == nil {
				return m.Version
			}
		}
	}
	return "local-or-unknown"
}

func observe(ctx context.Context, q subscription.Request, policy subscription.Recovery, key string, out io.Writer) error {
	c := subscription.TickFlowConfig{
		Token:        guanchao.NewTokenSource(guanchao.AccessToken{Value: key}, nil),
		ConfirmedCNY: map[model.InstrumentID]realtime.Units{},
	}
	for _, id := range q.IDs {
		c.ConfirmedCNY[id] = realtime.Units{}
	}
	p, err := subscription.NewTickFlow(c)
	if err != nil {
		return err
	}
	a, err := newAudit(q.IDs)
	if err != nil {
		return err
	}
	log := json.NewEncoder(out)
	if err := log.Encode(map[string]any{"stage": "start", "go": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH,
		"sdk": version(), "source": q.Source, "topic": q.Topic, "environment": q.Environment, "ids": q.IDs, "zone": "Asia/Shanghai",
		"extraAttempts": policy.Reconnects, "resources": snapshot()}); err != nil {
		return err
	}
	r, err := p.Consume(ctx, q, policy, func(_ context.Context, d subscription.Delivery[realtime.Message]) error {
		if d.Receipt != nil {
			return log.Encode(map[string]any{"stage": "confirmed", "at": time.Now().UTC(), "session": d.Session, "receipt": d.Receipt, "gap": d.Gap})
		}
		a.record(d.Session, *d.Event)
		return nil
	})
	// 只对达到调用方时限、没有其他故障的观察正常退出。零消息不证明可消费。
	kinds := model.ErrorKinds(err)
	end := "interrupted"
	if completed(ctx.Err(), err, r) {
		end = "duration"
		err = nil
	}
	if e := log.Encode(map[string]any{"stage": "end", "reason": end, "kinds": kinds, "resources": snapshot(), "report": r, "intervals": a.rows}); e != nil {
		return errors.Join(e, err)
	}
	return err
}

func completed(cause, err error, r subscription.Report) bool {
	if !errors.Is(cause, context.DeadlineExceeded) || !errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	// 底层读写或退订超时与观察时限可能同时发生，不能按同一分类吞掉。
	if errors.Is(err, model.ErrTimeout) || len(model.ErrorKinds(err)) != 1 {
		return false
	}
	if r.Gap != nil && r.Gap.Until.IsZero() || len(r.Receipt.Missing) > 0 {
		return false
	}
	return r.Last.Count > 0 && r.Last.Session == r.Sessions
}
