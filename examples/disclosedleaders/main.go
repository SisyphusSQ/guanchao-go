// 单券单日每次只查一项，默认不读密钥、不联网。代码只输出行数和错误类别。
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/asharehub"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func main() {
	source := flag.String("source", asharehub.Source, "asharehub 或 quantsonar")
	seats := flag.Bool("seats", false, "只查席位，默认只查统计")
	blocks := flag.Bool("blocks", false, "只查大宗交易，与 -seats 互斥")
	online := flag.Bool("online", false, "已获所选产品和个人服务器权限，并已核实证券、币种和预算")
	flag.Parse()
	if err := run(*source, *seats, *blocks, *online); err != nil {
		fmt.Fprintln(os.Stderr, "未完整取得", model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run(source string, seats, blocks, online bool) error {
	if seats && blocks {
		return model.ErrInvalidRequest
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	token := func(name string) guanchao.TokenSource {
		if !online {
			return guanchao.TokenSource{}
		}
		return guanchao.NewTokenSource(guanchao.AccessToken{Value: os.Getenv(name)}, nil)
	}
	var c *guanchao.Client
	var err error
	env := guanchao.WithEnvironment(guanchao.Server)
	switch source {
	case asharehub.Source:
		p := asharehub.TopList
		if seats {
			p = asharehub.TopInst
		} else if blocks {
			p = asharehub.BlockTrades
		}
		c, err = asharehub.NewClient(asharehub.Config{Products: []asharehub.Product{p}, Token: token("ASHAREHUB_API_KEY"), Transport: tr}, env)
	case quantsonar.Source:
		p := quantsonar.TopList
		if seats {
			p = quantsonar.TopInst
		} else if blocks {
			p = quantsonar.BlockTrades
		}
		c, err = quantsonar.NewClient(quantsonar.Config{Products: []quantsonar.Product{p}, Token: token("QUANTSONAR_API_KEY"), Transport: tr}, env)
	default:
		return model.ErrUnsupported
	}
	if err != nil {
		return err
	}
	sel := guanchao.Selection{Source: source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if blocks {
		return read(c, flow.ReportedBlockEndpoint(), sel, online, "2025-11-13")
	}
	if seats {
		return read(c, flow.ReportedSeatEndpoint(), sel, online, "2024-02-21")
	}
	return read(c, flow.ReportedListingEndpoint(), sel, online, "2024-02-21")
}

func read[T any](c *guanchao.Client, ep *guanchao.Endpoint[flow.TradingDayQuery, T], sel guanchao.Selection, online bool, day model.Date) error {
	q := flow.TradingDayQuery{ID: model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000001"}, Day: day, ConfirmedCNY: true}
	if !online {
		if err := guanchao.Check(c, ep, sel, q); err != nil {
			return err
		}
		fmt.Println("仅检查配置，未验证账户或网络")
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	r, err := guanchao.Query(ctx, c, ep, sel, q)
	fmt.Println("原报", len(r.Records), "缺口", len(r.Failures))
	return err
}
