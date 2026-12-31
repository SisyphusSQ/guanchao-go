// 只在明确确认本人使用权并选择标的后联网，不输出供应商资料。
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
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func main() {
	online := flag.Bool("online", false, "已有本人 QuantSonar 行业查询权限，同意使用一次账户额度")
	server := flag.Bool("server", false, "使用本人已获权的服务器")
	raw := flag.String("id", "", "完整股票标识")
	code := flag.String("industry", "", "查询某一级行业成员，读取一页当前资料")
	flag.Parse()
	if !*online || (*raw == "") == (*code == "") {
		flag.Usage()
		return
	}
	env := guanchao.Local
	if *server {
		env = guanchao.Server
	}
	if err := run(env, *raw, *code); err != nil {
		fmt.Fprintln(os.Stderr, "未完整取得行业记录", model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run(env guanchao.Environment, raw, code string) error {
	q := quantsonar.IndustryQuery{All: raw == "", Code: code}
	if !q.All {
		id, err := model.ParseInstrumentID(raw)
		if err != nil {
			return model.ErrInvalidRequest
		}
		q.ID = id
	}
	tr := &http.Transport{DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	c, err := quantsonar.NewClient(quantsonar.Config{
		Products:  []quantsonar.Product{quantsonar.Industries},
		Transport: tr, Token: guanchao.NewTokenSource(guanchao.AccessToken{Value: os.Getenv("QUANTSONAR_API_KEY")}, nil),
	}, guanchao.WithEnvironment(env))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	sel := guanchao.Selection{Source: quantsonar.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	r, err := guanchao.Query(ctx, c, quantsonar.IndustryEndpoint(), sel, q)
	fmt.Printf("状态 %s，路径 %d，缺口 %d，取得时间 %v\n", r.Completeness, len(r.Records), len(r.Failures), r.Meta.Collected)
	return err
}
