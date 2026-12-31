// 仅供已有 Massive 档位和相应 CME 直接许可的个人使用。默认离线，不读取密钥。
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/massive"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func main() {
	personal := flag.Bool("personal", false, "已核实 Massive 本人产品、场所、运行环境、用途、额度和留存权限")
	licensed := flag.Bool("cme", false, "已有 CME 覆盖本场所和用途的非展示直接许可")
	server := flag.Bool("server", false, "在本人获准的服务器环境中运行")
	venue := flag.String("venue", "", "交易场所 XCEC 或 XNYM")
	ticker := flag.String("ticker", "", "具体合约简码")
	delivery := flag.String("delivery", "", "完整交割年月 YYYY-MM")
	day := flag.String("day", "", "交易日 YYYY-MM-DD")
	flag.Parse()
	if !*personal || !*licensed {
		fmt.Println("未启用。先查阅 docs/sources/massive.md 确认两项授权。")
		return
	}
	env := guanchao.Local
	if *server {
		env = guanchao.Server
	}
	c, err := massive.NewClient(massive.Config{
		Grants: []massive.Grant{
			{Product: massive.Contracts, Venue: model.Venue(*venue), CMENonDisplay: *licensed},
			{Product: massive.Sessions, Venue: model.Venue(*venue), CMENonDisplay: *licensed},
		},
		Environments: env, Transport: http.DefaultTransport,
		Token: guanchao.NewTokenSource(guanchao.AccessToken{Value: os.Getenv("MASSIVE_API_KEY")}, nil),
	}, guanchao.WithEnvironment(env))
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	sel := guanchao.Selection{Source: massive.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	q := massive.Query{Ticker: *ticker, Delivery: *delivery, Day: model.Date(*day)}
	contracts, err := guanchao.Query(ctx, c, massive.ContractEndpoint(), sel, q)
	if err != nil {
		log.Fatal(err)
	}
	if len(contracts.Records) != 1 {
		log.Fatal("未取得单一合约")
	}
	contract := contracts.Records[0].Value
	bars, err := guanchao.Query(ctx, c, massive.SessionEndpoint(), sel, contract)
	for _, row := range bars.Records {
		v := row.Value
		fmt.Printf("%s %s %s %s/%s 窗口起点 %v 末笔 %v 结算 %v\n", contract.Ticker, contract.Delivery, v.Day, contract.Currency, contract.Per, v.WindowStart, v.Close, v.Settlement)
	}
	for _, failure := range bars.Failures {
		fmt.Println(failure)
	}
	if err != nil {
		log.Fatal(err)
	}
}
