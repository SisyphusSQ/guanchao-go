// 默认只读合成公告响应。-online 仅供已获历史公告及后台使用权的本人账户，会消耗额度。
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/meoz"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func read(ctx context.Context, online bool, q meoz.HistoryQuery) (model.Result[meoz.Announcement], error) {
	if !online {
		const synthetic = `{"code":200,"data":{"offset":0,"limit":500,"total":1,"fields":["symbol","event_date","title","announcement_type","content_url"],"items":[["000001","20260724","合成记录","other",null]]}}`
		at, _ := model.ParseInstant("2026-07-25T09:00:00+08:00")
		return meoz.ReadAnnouncements(ctx, meoz.HistoryQuery{Day: "2026-07-24", Limit: 500, MaxPages: 1},
			meoz.HistoryPage{Page: meoz.Page{HTTPStatus: 200, Limit: 500, Collected: at}, Body: strings.NewReader(synthetic)})
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	cfg := meoz.HistoryConfig{
		Token:     guanchao.NewTokenSource(guanchao.AccessToken{Value: os.Getenv("MEOZ_API_KEY")}, nil),
		Transport: tr, Products: []meoz.Product{meoz.CompanyAnnouncements},
	}
	c, err := meoz.NewHistoryClient(cfg, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		return model.Result[meoz.Announcement]{}, err
	}
	sel := guanchao.Selection{Source: meoz.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	return guanchao.Query(ctx, c, meoz.AnnouncementEndpoint(), sel, q)
}

func main() {
	online := flag.Bool("online", false, "本人已确认历史公告产品、服务器和预算")
	day := flag.String("day", "", "在线查询日期 YYYY-MM-DD")
	pages := flag.Int("pages", 1, "在线查询最大请求次数")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := read(ctx, *online, meoz.HistoryQuery{Day: model.Date(*day), Limit: 500, MaxPages: *pages})
	fmt.Printf("在线=%t 状态=%s 历史记录=%d 缺口=%d\n", *online, r.Completeness, len(r.Records), len(r.Failures))
	if err != nil {
		log.Fatal(err)
	}
}
