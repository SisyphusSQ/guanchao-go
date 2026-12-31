// 默认离线回放合成事实。-online 只适用于已有 QuantSonar 分红产品权益的本人。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"math/big"
	"net/http"
	"os"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func main() {
	live := flag.Bool("online", false, "确认已有本人分红产品及按所选环境查询的权限，读取单股当前原报")
	server := flag.Bool("server", false, "在有权使用的本人服务器运行")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	var err error
	if *live {
		err = online(ctx, *server)
	} else {
		err = replay(ctx)
	}
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, "查询未完成", model.ErrorKinds(err))
		os.Exit(1)
	}
}

func online(ctx context.Context, server bool) error {
	environment := guanchao.Local
	if server {
		environment = guanchao.Server
	}
	t := &http.Transport{}
	defer t.CloseIdleConnections()
	cfg := quantsonar.Config{
		Token:     guanchao.NewTokenSource(guanchao.AccessToken{Value: os.Getenv("QUANTSONAR_API_KEY")}, nil),
		Products:  []quantsonar.Product{quantsonar.Dividends},
		Transport: t,
	}
	c, err := quantsonar.NewClient(cfg, guanchao.WithEnvironment(environment))
	if err != nil {
		return err
	}

	q := quantsonar.DividendQuery{ConfirmedCNY: true, ID: model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "stock", Code: "601398"}, ExDate: "2024-07-16"}
	s := guanchao.Selection{Source: quantsonar.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	r, err := guanchao.Query(ctx, c, quantsonar.DividendEndpoint(), s, q)
	// 对照发行人公开实施公告，不打印供应商正文，不从原报构造虚假的历史版。
	matched := 0
	for _, row := range r.Records {
		v := row.Value
		if v.Cash.Number != nil && v.Cash.Number.Rat().Cmp(big.NewRat(3064, 10000)) == 0 && v.RecordDate == "2024-07-15" {
			matched++
		}
	}
	fmt.Printf("原报 %d 条，登记日和含税金额相符 %d 条，缺口 %d，完整性 %s\n", len(r.Records), matched, len(r.Failures), r.Completeness)
	if err == nil && (len(r.Records) != 1 || matched != 1) {
		return model.ErrData
	}
	return err
}

func replay(ctx context.Context) error {
	id := model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000007"}
	base := model.DecimalFromInt(10)
	cash, err := model.ParseValue("1.50", model.UnitCurrency, model.CurrencyCNY)
	if err != nil {
		return err
	}
	at, err := model.ParseInstant(time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	plan := equity.Plan{Disclosure: equity.Disclosure{ID: id, PlanID: "sample", Version: "v1", Reference: "synthetic", Published: model.Publication{Day: "2024-05-06", Zone: "Asia/Shanghai"}},
		Collected: &at, Stage: equity.Implemented, Actions: []equity.Action{{Kind: equity.CashDividend, Tax: equity.Gross, Base: &base, Amount: cash,
			Dates: equity.Dates{Record: "2024-05-13", Ex: "2024-05-14"}, Planned: equity.Dates{Credit: "2024-05-14"}}}}
	b, err := equity.NewBook("example-issuer", []equity.Plan{plan})
	if err != nil {
		return err
	}
	q := equity.EventQuery{ID: id, Dates: model.DateRange{Start: "2024-05-01", End: "2024-05-31"}, By: equity.ExDate, AsOf: time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC)}
	r, err := b.Events(ctx, q)
	if err != nil {
		return err
	}
	if len(r.Records) != 1 {
		return model.ErrData
	}
	fmt.Println("合成公告，税前每股元", r.Records[0].Value.PerShare)
	q.By = equity.CreditDate
	if _, err = b.Events(ctx, q); !errors.Is(err, equity.ErrMissingDate) {
		return model.ErrData
	}
	fmt.Println("只有计划派息日，到账未知")
	return nil
}
