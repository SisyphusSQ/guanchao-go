// 本示例默认离线。显式指定 -listen 后才读取本人账户凭据并连接两个示例证券。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/subscription"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow/realtime"
)

func main() {
	listen := flag.Bool("listen", false, "已核本人用途、两只示例人民币股票和频道权益，连接 TickFlow 原生推送")
	depth := flag.Bool("depth", false, "确认另有深度产品权限，选择盘口频道")
	flag.Parse()
	if !*listen {
		fmt.Println("未连接。仅限已获权账户，核对 docs/tickflow-push.md 后使用 -listen。")
		return
	}
	topic := subscription.Quotes
	if *depth {
		topic = subscription.OrderBook
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	err := consume(ctx, topic)
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, "推送未完成", model.ErrorKinds(err))
		os.Exit(1)
	}
}

func consume(ctx context.Context, topic string) (err error) {
	ids := []model.InstrumentID{
		{Market: "CN", Venue: "XSHG", Asset: "stock", Code: "600000"},
		{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000001"},
	}
	config := subscription.TickFlowConfig{
		Token:        guanchao.NewTokenSource(guanchao.AccessToken{Value: os.Getenv("TICKFLOW_API_KEY")}, nil),
		ConfirmedCNY: map[model.InstrumentID]realtime.Units{ids[0]: {}, ids[1]: {}},
	}
	p, err := subscription.NewTickFlow(config)
	if err != nil {
		return err
	}
	q := subscription.Request{Source: "tickflow", Topic: topic, Environment: guanchao.Local, Use: admission.PersonalResearch, IDs: ids}
	s, receipt, err := p.Subscribe(ctx, q)
	fmt.Printf("确认 %d，未确认 %d\n", len(receipt.Confirmed), len(receipt.Missing))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	for range 3 {
		v, e := s.Next()
		if e != nil {
			return e
		}
		fmt.Println(v.Topic, v.OriginalCode, v.Phase, v.At, v.Meta.Collected)
	}
	return nil
}
