// 本例默认只核对输入。显式确认产品和个人研究权限后，才发起一次账户请求。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func main() {
	online := flag.Bool("online", false, "已核对本人 PRO 指数成分权重产品、代码和运行环境授权，访问一次")
	server := flag.Bool("server", false, "本人控制的服务器")
	id := flag.String("id", "CN:XSHG:index:000300", "已确认的指数标识")
	day := flag.String("day", "2026-11-30", "来源权重日")
	flag.Parse()
	instrument, err := model.ParseInstrumentID(*id)
	if err != nil {
		log.Fatal("指数标识无效")
	}
	env := gc.Local
	if *server {
		env = gc.Server
	}
	token := ""
	if *online {
		token = os.Getenv("QUANTSONAR_API_KEY")
	}
	tr := &http.Transport{DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	c, err := qs.NewClient(qs.Config{Transport: tr, Token: gc.NewTokenSource(gc.AccessToken{Value: token}, nil), Products: []qs.Product{qs.IndexWeights}}, gc.WithEnvironment(env))
	if err != nil {
		log.Fatal(err)
	}
	sel := gc.Selection{Source: qs.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	q := qs.IndexQuery{ID: instrument, Day: model.Date(*day)}
	if err := gc.Check(c, qs.IndexWeightEndpoint(), sel, q); err != nil {
		log.Fatal(err)
	}
	if !*online {
		fmt.Println("已核对本地请求，未读取凭据或访问服务")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := gc.Query(ctx, c, qs.IndexWeightEndpoint(), sel, q)
	if err != nil && len(r.Records) == 0 {
		log.Fatal(err)
	}
	var count int
	for _, v := range r.Records {
		if v.Value.Weight != nil {
			count++
		}
	}
	fmt.Printf("来源 %s，日期 %s，取得 %v，状态 %s，记录 %d，可读权重 %d，缺口 %d\n", r.Meta.Source, q.Day, r.Meta.Collected, r.Completeness, len(r.Records), count, len(r.Failures))
	if errors.Is(err, qs.ErrUnverifiedIndexWeights) {
		fmt.Println("无法确认全量、原报分母和披露版本，不得重标或跨日填充")
	}
	if err != nil {
		log.Fatal(err)
	}
}
