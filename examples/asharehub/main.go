// 示例仅在显式确认产品后查询本人有权使用的接待日原报，不取正文。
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
	"github.com/SisyphusSQ/guanchao-go/v2/asharehub"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func main() {
	online := flag.Bool("surveys", false, "已确认活动产品、个人研究和当前后台环境的权限")
	details := flag.Bool("participants", false, "另确认参与记录的查询权，核对原报仅有的一场")
	flag.Parse()
	if !*online {
		fmt.Println("默认离线。示例按接待日查活动，另行选择参与记录。")
		return
	}
	if err := query(*details); err != nil {
		fmt.Fprintln(os.Stderr, "查询未完成", model.ErrorKinds(err))
		os.Exit(1)
	}
}

func query(details bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	products := []asharehub.Product{asharehub.InstitutionalSurveys}
	if details {
		products = append(products, asharehub.SurveyParticipants)
	}
	token := guanchao.NewTokenSource(guanchao.AccessToken{Value: os.Getenv("ASHAREHUB_API_KEY")}, nil)
	c, err := asharehub.NewClient(asharehub.Config{Token: token, Transport: tr, Products: products}, guanchao.WithEnvironment(guanchao.Server))
	if err != nil {
		return err
	}
	sel := guanchao.Selection{Source: asharehub.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	q := asharehub.SurveyQuery{DayQuery: asharehub.DayQuery{
		ID:  model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "301177"},
		Day: "2025-08-29", Limit: 100, MaxPages: 1,
	}}
	r, err := guanchao.Query(ctx, c, asharehub.SurveyEndpoint(), sel, q)
	fmt.Println("活动原报行", len(r.Records), "失败项", len(r.Failures))
	if err != nil || !details || len(r.Records) != 1 {
		return err
	}
	pq := r.Records[0].Value.ParticipantQuery(500, 1)
	p, err := guanchao.Query(ctx, c, asharehub.ParticipantEndpoint(), sel, pq)
	fmt.Println("参与原报行", len(p.Records), "失败项", len(p.Failures))
	return err
}
