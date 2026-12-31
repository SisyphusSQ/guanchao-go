// 默认仅解析合成元数据。选择 -online 时调用本人已获权的历史问答产品，不取正文。
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/meoz"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func main() {
	online := flag.Bool("online", false, "本人已确认历史问答权限、服务器与一页额度")
	day := flag.String("day", "2026-07-24", "回答日 YYYY-MM-DD")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	r, err := read(ctx, *online, model.Date(*day))
	cancel()
	fmt.Println("原报版本数", len(r.Records), "覆盖", r.Completeness, "缺口", len(r.Failures))
	if err != nil {
		fmt.Fprintln(os.Stderr, model.ErrorKinds(err))
		os.Exit(1)
	}
}

func read(ctx context.Context, online bool, day model.Date) (model.Result[meoz.ReportedQA], error) {
	q := meoz.QAQuery{ID: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000001"},
		HistoryQuery: meoz.HistoryQuery{Day: day, Limit: 100, MaxPages: 1}}
	if !online {
		const fixture = `{"code":200,"data":{"offset":0,"limit":100,"total":1,"fields":["symbol","event_date","qa_id","question_time","answer_time","revision_no","version_ambiguous"],"items":[["000001","20260724","example","2026-07-20 09:20:00","2026-07-24 16:00:00",1,false]]}}`
		at, _ := model.ParseInstant("2026-07-25T08:00:00+08:00")
		return meoz.ReadQA(ctx, q, meoz.HistoryPage{Page: meoz.Page{HTTPStatus: 200, Limit: 100, Collected: at}, Body: strings.NewReader(fixture)})
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	client, err := meoz.NewHistoryClient(meoz.HistoryConfig{
		Products: []meoz.Product{meoz.InteractiveQA}, Transport: tr, Token: gc.NewTokenSource(gc.AccessToken{Value: os.Getenv("MEOZ_API_KEY")}, nil),
	}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		return model.Result[meoz.ReportedQA]{}, err
	}
	sel := gc.Selection{Source: meoz.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	return gc.Query(ctx, client, meoz.QAEndpoint(), sel, q)
}
