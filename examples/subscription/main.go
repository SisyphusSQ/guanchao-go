// 本例只用受控适配器演示确认、一次读取和退订，不会建立外部连接。
package main

import (
	"context"
	"fmt"
	"io"
	"log"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/subscription"
)

var path = subscription.Path{Source: "example-feed", Topic: "quotes", Market: "CN", Venue: "XSHG", Asset: "stock", Environments: guanchao.Local}
var id = model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "stock", Code: "600000"}

func sample() subscription.Event[model.Value] {
	at, _ := model.ParseInstant("2026-01-05T10:30:00.000+08:00")
	collected, _ := model.ParseInstant("2026-01-05T10:30:00.220+08:00")
	price, _ := model.ParseValue("10.00", model.UnitCurrency, model.CurrencyCNY)
	return subscription.Event[model.Value]{
		Topic: path.Topic, ID: id, OriginalCode: "600000.SH", Phase: subscription.Snapshot,
		Zone: "Asia/Shanghai", At: &at, TradingDay: "2026-01-05", Value: price,
		Meta: model.Provenance{Source: path.Source, Method: model.MethodCustom, Origin: model.OriginRaw,
			Coverage: model.Coverage{Market: id.Market}, Precision: model.PrecisionMillisecond, Collected: &collected},
	}
}

func synthetic(_ context.Context, q subscription.Request) (subscription.Connection[model.Value], error) {
	sent := false
	return subscription.Connection[model.Value]{
		Confirmed: q.IDs,
		Read: func() (subscription.Event[model.Value], error) {
			if sent {
				return subscription.Event[model.Value]{}, io.EOF
			}
			sent = true
			return sample(), nil
		},
		Close: func() error { return nil },
	}, nil
}

func request() subscription.Request {
	return subscription.Request{Source: path.Source, Topic: path.Topic, IDs: []model.InstrumentID{id}, Environment: guanchao.Local}
}

func run(ctx context.Context) error {
	p, err := subscription.NewProvider([]subscription.Path{path}, synthetic)
	if err != nil {
		return err
	}
	q := request()
	if err := p.Check(q); err != nil {
		return err
	}
	s, r, err := p.Subscribe(ctx, q)
	if err != nil {
		return err
	}
	defer s.Close()
	event, err := s.Next()
	if err != nil {
		return err
	}
	fmt.Printf("synthetic %s confirmed=%d %s %s %s %s %s\n", event.Meta.Source, len(r.Confirmed), event.Phase, event.OriginalCode, event.At, event.Value.Number, event.Value.Currency)
	return s.Close()
}

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}
