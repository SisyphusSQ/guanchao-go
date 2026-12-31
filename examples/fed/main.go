// 默认仅检查准入。-online 只取一次美联储新闻稿订阅，逐页显示索引条数。
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/fed"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func main() {
	online := flag.Bool("online", false, "已确认本人非商业研究用途和低频订阅条件，读取一次当期索引")
	flag.Parse()
	fmt.Println(fed.Attribution)
	tr := &http.Transport{Proxy: http.ProxyFromEnvironment}
	defer tr.CloseIdleConnections()
	c, err := fed.NewClient(fed.Config{Transport: tr}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		log.Fatal(err)
	}
	sel := gc.Selection{Source: fed.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	ep := fed.PressEndpoint()
	if !*online {
		if err := gc.Check(c, ep, sel, fed.Query{}); err != nil {
			log.Fatal(err)
		}
		fmt.Println("准入已核对，未联网")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := gc.Query(ctx, c, ep, sel, fed.Query{})
	fmt.Println("采集", r.Meta.Collected, "可读", len(r.Records), "状态", r.Completeness)
	if err != nil {
		log.Fatal(model.ErrorKinds(err))
	}
	var cursor string
	for {
		p, err := fed.Page(r, 5, cursor)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println("本页", len(p.Result.Records))
		if p.Next == "" {
			return
		}
		cursor = p.Next
	}
}
