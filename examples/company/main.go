// 默认展示同一主体的两种证券。仅在已获权时显式指定一个在线产品。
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
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func main() {
	product := flag.String("product", "", "已获权的单个产品 stocks 或 main_business。留空离线")
	server := flag.Bool("server", false, "在本人已获权的非交互服务器运行")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	err := run(ctx, quantsonar.Product(*product), *server)
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, "公司资料未完整取得，请核对授权、日期及缺报")
		os.Exit(1)
	}
}

func run(ctx context.Context, p quantsonar.Product, server bool) error {
	id := model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "001872"}
	if p == "" {
		b := id
		b.Code = "201872"
		record := security.Company{Issuer: "sample", Name: "示例公司", Business: "示例主营业务",
			Updated: "2025-06-30", Effective: model.DateRange{Start: "2025-06-30", End: "2025-06-30"},
			Securities: []security.CompanyStock{{ID: "A", Instrument: id, Currency: "CNY"}, {ID: "B", Instrument: b, Currency: "HKD"}},
			Notice:     content.Origin{ID: content.ID{Namespace: "sample", Value: "half", Version: "1"}, Publisher: "示例公司", Published: model.Publication{Day: "2025-08-28", Zone: "Asia/Shanghai"}},
		}
		q := security.CompanyQuery{Instrument: &b, Day: "2025-06-30", AsOf: time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)}
		r, err := security.CompanyAt(ctx, "sample", []security.Company{record}, q)
		for _, row := range r.Records {
			fmt.Println(row.Value.Name, len(row.Value.Securities), row.Value.Business)
		}
		return err
	}
	if p != quantsonar.Stocks && p != quantsonar.MainBusiness {
		return model.ErrUnsupported
	}
	env := gc.Local
	if server {
		env = gc.Server | gc.Scheduled
	}
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	c, err := quantsonar.NewClient(quantsonar.Config{Transport: tr, Products: []quantsonar.Product{p},
		Token: gc.NewTokenSource(gc.AccessToken{Value: os.Getenv("QUANTSONAR_API_KEY")}, nil)}, gc.WithEnvironment(env))
	if err != nil {
		return err
	}
	sel := gc.Selection{Method: model.MethodOnline, Source: quantsonar.Source, Use: admission.PersonalResearch}
	if p == quantsonar.Stocks {
		r, err := gc.Query(ctx, c, quantsonar.StockReferenceEndpoint(), sel, id)
		fmt.Println("证券资料", len(r.Records), "失败项", len(r.Failures), r.Completeness)
		return err
	}
	r, err := gc.Query(ctx, c, quantsonar.BusinessEndpoint(), sel, quantsonar.BusinessQuery{ID: id, PeriodEnd: "2025-12-31"})
	fmt.Println("主营构成", len(r.Records), "失败项", len(r.Failures), r.Completeness)
	return err
}
