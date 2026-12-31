// 按个人研究用途订阅一次国家统计局数据发布栏目。默认只做本地检查。
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/nbs"
)

func run(ctx context.Context, online bool) error {
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	c, err := nbs.NewClient(nbs.Config{Transport: tr}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		return err
	}
	ep := nbs.NewsEndpoint()
	sel := guanchao.Selection{Source: nbs.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	q := nbs.NewsQuery{}
	if err := guanchao.Check(c, ep, sel, q); err != nil {
		return err
	}
	if !online {
		fmt.Println("已检查国家统计局数据发布栏目索引准入，尚未联网")
		return nil
	}
	r, err := guanchao.Query(ctx, c, ep, sel, q)
	fmt.Printf("引自国家统计局网站 www.stats.gov.cn 获取=%v 状态=%s 条目=%d 失败=%d\n", r.Meta.Collected, r.Completeness, len(r.Records), len(r.Failures))
	if err != nil {
		return err
	}

	// 实际使用时可从可信的私有存储解析上次成功保存的续点。
	var after nbs.NewsCheckpoint
	for {
		page, err := nbs.NewsChanges(ctx, r, after, 25)
		if err != nil {
			return err
		}
		for _, row := range page.Result.Records {
			v := row.Value
			fmt.Printf("栏目=%s 编号=%s 发布日=%s %s\n", v.Channel, v.ID, v.Published.Day, v.Published.Zone)
		}
		// 处理成功再保存 page.Checkpoint.MarshalBinary()。示例不落盘。
		after = page.Checkpoint
		if !page.More {
			return nil
		}
	}
}

func main() {
	online := flag.Bool("online", false, "确认本人研究用途及频率，低频订阅一次")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := run(ctx, *online); err != nil {
		log.Fatal(err)
	}
}
