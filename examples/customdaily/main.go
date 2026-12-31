// 这是外部调用方的单能力适配器示例。示例数据均为合成记录。
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

const records = `2024-04-01,12.20,12.50,12.10,12.30,100,1230.00
2024-04-02,12.30,12.60,12.20,12.50,200,2500.00
2024-04-03,12.50,12.70,12.30,,300,3750.00
`

func openLedger(ctx context.Context, key string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if key != "ledger-A07" {
		return nil, model.ErrNotCovered
	}
	return io.NopCloser(strings.NewReader(records)), nil
}

// 这是消费方自定义的分钟请求定义。日线适配器并未注册这种能力。
var minute = guanchao.NewEndpoint[model.InstrumentID, model.Value]("example.minute", func(q model.InstrumentID) (guanchao.Scope, error) {
	return guanchao.Scope{Market: q.Market, Venue: q.Venue, Asset: q.Asset, Granularity: "1min"}, q.Validate()
})

func run(ctx context.Context) error {
	client, err := register(openLedger)
	if err != nil {
		return err
	}
	q := stock.DailyRequest{ID: id, Dates: coverage}
	daily, err := stock.QueryDaily(ctx, client, selection, q)
	result := daily.Result
	for _, r := range result.Records {
		v := r.Value
		fmt.Println(result.Meta.Source, v.ID.Code, v.Date, v.Close.Normalized.Number, v.Close.Normalized.Currency)
	}
	if err != nil {
		if !errors.Is(err, model.ErrPartial) {
			return err
		}
		for _, f := range result.Failures {
			fmt.Println(result.Completeness, f.Coverage.Dates.Start, f.Coverage.Dates.End, f.Err.Kind)
		}
	}
	q.Dates = model.DateRange{Start: "2024-04-06", End: "2024-04-07"}
	empty, err := stock.QueryDaily(ctx, client, selection, q)
	if err != nil {
		return err
	}
	fmt.Println("empty", empty.Result.Empty())

	_, err = guanchao.Query(ctx, client, minute, selection, id)
	if !errors.Is(err, model.ErrUnsupported) {
		return errors.New("分钟能力声明异常")
	}
	fmt.Println("minute", err)
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	_, err = stock.QueryDaily(stopped, client, selection, q)
	if !errors.Is(err, context.Canceled) {
		return errors.New("取消未生效")
	}
	fmt.Println("stop", err)
	return nil
}

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}
