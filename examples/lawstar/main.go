// 默认使用合成资料演示离线读取与官方版本核对。-stdin 只供本人有权处理的单页原响应。
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/lawstar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/news"
)

const example = `{"code":"200","data":{"page":1,"pageSize":50,"count":1,"totalPage":1,
"lawdata":[{"lawId":"item1","lawName":"样例办法","issuingNo":"样例〔2026〕1号","deptName":"示例机关",
"releaseYearMonthDate":"2026-05-10","implementYearMonthDate":"2026-08-01","delete":"否",
"timeliness":"尚未实施","potencyLevel":[{"level1Id":"01","level1Name":"示例规章"}]}]}}`

func run(stdin bool, batch, stamp string, status int) error {
	p := lawstar.Page{Batch: batch, HTTPStatus: status, Body: os.Stdin}
	if !stdin {
		p = lawstar.Page{Batch: "sample", HTTPStatus: 200, Body: strings.NewReader(example)}
		stamp = "2026-05-11T08:30:00+08:00"
	}
	var err error
	p.Collected, err = model.ParseInstant(stamp)
	if err != nil {
		return err
	}
	res, err := lawstar.ReadChanges([]lawstar.Page{p})
	fmt.Printf("状态=%s 条目=%d 缺口=%d\n", res.Completeness, len(res.Records), len(res.Failures))
	if err != nil || stdin {
		return err
	}
	// 以下三项分别来自订阅、持有人的映射和已核的正式公告。不得从订阅字段自动生成后两项。
	change := res.Records[0].Value
	link := lawstar.Reference{Batch: "sample", LawID: "item1", Official: content.ID{Namespace: "agency", Value: "document1", Version: "issued"}}
	first, err := model.ParseInstant("2026-05-11T07:00:00+08:00")
	if err != nil {
		return err
	}
	official := news.Entry{
		Origin: content.Origin{ID: link.Official, Publisher: "示例机关", URL: "https://example.org/doc/1",
			Published: model.Publication{Day: "2026-05-10", Zone: "Asia/Shanghai"}},
		Title: "样例办法", Action: news.Release,
		Regulation: &news.Regulation{Authority: "示例机关", Category: "规章", Number: "样例〔2026〕1号",
			Effective: "2026-08-01", FirstCollected: first},
	}
	if err := change.CheckReference(link, official, p.Collected.Time().Add(time.Minute)); err != nil {
		return err
	}
	m, err := official.Regulation.On("2026-05-11")
	fmt.Println("已核对样例版本，施行日期比较", m.Effective)
	return err
}

func main() {
	stdin := flag.Bool("stdin", false, "已确认接收与处理权，从标准输入读取一页响应")
	batch := flag.String("batch", "", "该次已核批次标识")
	stamp := flag.String("collected", "", "该页的实际取得时刻，含时区偏移")
	status := flag.Int("status", 0, "该页原始 HTTP 状态码")
	flag.Parse()
	if err := run(*stdin, *batch, *stamp, *status); err != nil {
		log.Fatal(err)
	}
}
