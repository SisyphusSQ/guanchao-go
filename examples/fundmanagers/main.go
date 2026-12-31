// 默认回放合成的交接公告。手工指定 -online 才发起一次本人获权的名单查询。
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	lx "github.com/SisyphusSQ/guanchao-go/v2/lixinger"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func main() {
	online := flag.Bool("online", false, "已确认本人的基金经理名录、所选环境及额度许可")
	server := flag.Bool("server", false, "使用本人服务器")
	flag.Parse()
	if err := run(*online, *server); err != nil {
		fmt.Fprintln(os.Stderr, model.ErrorKinds(err))
		os.Exit(1)
	}
}
func run(online, server bool) error {
	env := gc.Local
	if server {
		env = gc.Server
	}
	key := ""
	if online {
		key = os.Getenv("LIXINGER_TOKEN")
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	c, err := lx.NewClient(lx.Config{Products: []lx.Product{lx.FundManagers}, Token: gc.NewTokenSource(gc.AccessToken{Value: key}, nil), Transport: tr, Windows: []gc.HTTPWindow{{Requests: 1, Period: 24 * time.Hour}}}, gc.WithEnvironment(env))
	if err != nil {
		return err
	}
	sel := gc.Selection{Source: lx.Source, Use: admission.PersonalResearch, Method: model.MethodOnline}
	q := lx.FundCodes{"161715"}
	if !online {
		if err = gc.Check(c, lx.FundManagerEndpoint(), sel, q); err != nil {
			return err
		}
		pub := model.Publication{Day: "2025-02-01", Zone: "Asia/Shanghai"}
		at := time.Date(2025, 2, 2, 0, 0, 0, 0, time.UTC)
		h := fund.ManagerHistory{Source: "demo", Product: "example", Dates: model.DateRange{Start: "2025-01-01", End: "2025-02-03"}, Through: at,
			Terms: []fund.ManagerTerm{
				{TermID: "a1", PersonID: "a", Name: "甲", Reference: "handover", Version: "1", Published: pub, Appointment: "2025-01-01", Departure: "2025-02-03"},
				{TermID: "b1", PersonID: "b", Name: "乙", Reference: "handover", Version: "1", Published: pub, Appointment: "2025-02-03"},
			}}
		for _, d := range []model.Date{"2025-02-02", "2025-02-03"} {
			r, err := h.Lookup(d, at)
			if err != nil {
				return err
			}
			for _, row := range r.Records {
				fmt.Println("离线回放", d, row.Value.Name, row.Value.State, row.Value.DepartureKnown)
			}
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := gc.Query(ctx, c, lx.FundManagerEndpoint(), sel, q)
	fmt.Println("名单", r.Completeness, len(r.Records), "缺口", len(r.Failures))
	return err
}
