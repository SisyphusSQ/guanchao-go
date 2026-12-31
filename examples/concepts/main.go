// 默认只查合成档案。联网时一次只选名录或成分，不输出供应商资料。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
	"github.com/SisyphusSQ/guanchao-go/v2/sector"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func main() {
	online := flag.Bool("online", false, "已获本人 QuantSonar 对应 PRO 权益，允许一次请求")
	server := flag.Bool("server", false, "已获个人服务器使用权")
	list := flag.Bool("list", false, "查单日板块名录，默认查成分")
	day := flag.String("day", "", "交易日 YYYY-MM-DD")
	code := flag.String("board", "", "供应商板块原码")
	raw := flag.String("id", "", "完整当期股票标识")
	flag.Parse()
	var err error
	if !*online {
		err = demo()
	} else {
		env := guanchao.Local
		if *server {
			env = guanchao.Server
		}
		err = fetch(env, *list, model.Date(*day), *code, *raw)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "未完整取得概念资料", model.ErrorKinds(err))
		os.Exit(1)
	}
}

func demo() error {
	dates := model.DateRange{Start: "2025-06-06", End: "2025-06-09"}
	pub := model.Publication{Day: "2025-06-05", Zone: "Asia/Shanghai"}
	scope := security.Scope{Market: "CN", Venue: "XSHG", Asset: model.AssetStock}
	entries := []security.Entry{{ID: "demo-a", Instrument: model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: model.AssetStock, Code: "01"}}}
	symbols, err := security.NewDirectory("own-symbols", []security.Snapshot{{Scope: scope, Dates: dates, Published: pub, Complete: true, Entries: entries}}, scope)
	if err != nil {
		return err
	}
	key := sector.Key{Market: "CN", System: "示例", Kind: sector.Concept, Version: "演示版"}
	enter := sector.Change{Day: dates.Start, Published: pub}
	leave := sector.Change{Day: dates.End, Published: model.Publication{Day: dates.Start, Zone: pub.Zone}}
	a := sector.Archive{
		Header: sector.Header{Key: key, Dates: dates, Published: pub, Scope: "示例证券", Complete: true, Edition: "1"},
		Nodes:  []sector.Node{{Code: "A", Level: 1}, {Code: "B", Level: 1}},
		Rows:   []sector.Assignment{{ID: "demo-a", Code: "A", Enter: enter, Leave: &leave}, {ID: "demo-a", Code: "B", Enter: enter}},
	}
	data, err := json.Marshal([]sector.Archive{a})
	if err != nil {
		return err
	}
	d, err := sector.Read("own-concepts", bytes.NewReader(data), symbols)
	if err != nil {
		return err
	}
	q := sector.HistoryRequest{Key: key, ID: "demo-a", Days: []model.Date{dates.Start, dates.End}, AsOf: time.Date(2025, 6, 9, 12, 0, 0, 0, time.UTC)}
	r, err := d.History(context.Background(), q)
	if err != nil {
		return err
	}
	for _, row := range r.Records {
		v := row.Value
		fmt.Printf("示例 %s，所属概念 %d，明确调出 %d\n", v.Day, len(v.Members[0].Paths), len(v.Withdrawals))
	}
	return nil
}

func fetch(env guanchao.Environment, list bool, day model.Date, code, raw string) error {
	product := quantsonar.ConceptMembers
	q := quantsonar.ConceptMemberQuery{Day: day, Code: code}
	if list {
		if raw != "" {
			return model.ErrInvalidRequest
		}
		product = quantsonar.Concepts
	} else if raw != "" {
		id, err := model.ParseInstrumentID(raw)
		if err != nil {
			return model.ErrInvalidRequest
		}
		q.ID = id
	}
	tr := &http.Transport{DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	c, err := quantsonar.NewClient(quantsonar.Config{
		Products: []quantsonar.Product{product}, Transport: tr,
		Token: guanchao.NewTokenSource(guanchao.AccessToken{Value: os.Getenv("QUANTSONAR_API_KEY")}, nil),
	}, guanchao.WithEnvironment(env))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s := guanchao.Selection{Source: quantsonar.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	if list {
		return report(guanchao.Query(ctx, c, quantsonar.ConceptEndpoint(), s, quantsonar.ConceptQuery{Day: day, Code: code}))
	}
	return report(guanchao.Query(ctx, c, quantsonar.ConceptMemberEndpoint(), s, q))
}

func report[T any](r model.Result[T], err error) error {
	fmt.Printf("状态 %s，记录 %d，缺口 %d，取得时间 %v\n", r.Completeness, len(r.Records), len(r.Failures), r.Meta.Collected)
	return err
}
