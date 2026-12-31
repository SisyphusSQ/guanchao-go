// 只核本人名单在一个按日文件中的方向。默认预检，不请求数据。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/moneytree"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func main() {
	day := flag.String("day", "", "已核交易日 YYYY-MM-DD，随后列出完整证券身份")
	online := flag.Bool("personal-research", false, "本人有权非商业使用，已核当日人民币 A 股名单及匿名额度，实际取一份文件")
	server := flag.Bool("server", false, "本人服务器定时使用")
	flag.Parse()
	if flag.NArg() == 0 {
		flag.Usage()
		return
	}
	var ids []model.InstrumentID
	for _, arg := range flag.Args() {
		id, err := model.ParseInstrumentID(arg)
		if err != nil {
			log.Fatal(err)
		}
		ids = append(ids, id)
	}
	env := guanchao.Local
	if *server {
		env = guanchao.Server | guanchao.Scheduled
	}
	tr := &http.Transport{DisableKeepAlives: true}
	c, err := moneytree.NewClient(moneytree.Config{Transport: tr, ByDate: true, ConfirmedCNY: ids}, guanchao.WithEnvironment(env))
	if err != nil {
		log.Fatal(err)
	}
	ep := moneytree.DailyReferenceEndpoint()
	sel := guanchao.Selection{Source: moneytree.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if !*online {
		if err := guanchao.Check(c, ep, sel, model.Date(*day)); err != nil {
			log.Fatal(err)
		}
		fmt.Println("请求预检通过，未访问网络")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := guanchao.Query(ctx, c, ep, sel, model.Date(*day))
	if len(out.Records)+len(out.Failures) > 0 {
		fmt.Printf("交易日 %s 采集 %v 名单覆盖 %s\n", *day, out.Meta.Collected, out.Completeness)
		summarize(out)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func summarize(out model.Result[moneytree.DailyReference]) {
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		var up, down, flat, noBase, zero, missing, conflict, other int
		for _, record := range out.Records {
			v := record.Value
			if v.ID.Venue != venue {
				continue
			}
			switch {
			case v.Volume.Number.Sign() == 0:
				zero++
			case v.PreClose.Number == nil || v.PreClose.Number.Sign() == 0:
				noBase++
			default:
				switch v.Close.Number.Cmp(*v.PreClose.Number) {
				case 1:
					up++
				case -1:
					down++
				case 0:
					flat++
				}
			}
		}
		for _, f := range out.Failures {
			if f.Instrument.Venue != venue {
				continue
			}
			switch {
			case errors.Is(f.Err, stock.ErrMissingDay):
				missing++
			case errors.Is(f.Err, stock.ErrConflict):
				conflict++
			default:
				other++
			}
		}
		total := up + down + flat + noBase + zero + missing + conflict + other
		if total > 0 {
			fmt.Printf("%s 名单 %d 涨 %d 跌 %d 平 %d 无基准 %d 零量 %d 缺行 %d 冲突 %d 其他失败 %d\n",
				venue, total, up, down, flat, noBase, zero, missing, conflict, other)
		}
	}
}
