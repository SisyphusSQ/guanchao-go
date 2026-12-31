package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/pcf"
)

func exchange(args []string, input io.Reader, output io.Writer) error {
	fs := flag.NewFlagSet("pcf", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	research := fs.Bool("research", false, "本人已核对来源条件，有权将所选清单用于个人非商业研究")
	online := fs.Bool("online", false, "从所选来源取得单份公告，无此选项时从标准输入读取")
	var bulletin string
	fs.Func("efunds-url", "易方达 159901 官网页面提供的 ETF100 档案公开链接，须同时指定 -online", func(s string) error {
		if s == "" || bulletin != "" {
			return errors.New("须提供单份公开链接")
		}
		bulletin = s
		return nil
	})
	symbol := fs.String("symbol", "", "已核实的 ETF 交易代码和场所，如 510300.SH 或 159949.SZ")
	date := fs.String("day", "", "预期业务日 YYYY-MM-DD")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || !*research || bulletin != "" && !*online {
		return errors.New("用法 pcf -research -symbol 510300.SH -day YYYY-MM-DD，默认读标准输入，增加 -online 才直连交易所。读取易方达 159901 档案时用 -online -efunds-url 公开链接。仅在确认有权用于个人非商业研究后传入 -research")
	}
	code, market, _ := strings.Cut(*symbol, ".")
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
		return errors.New("请指定六位 ETF 交易代码及 .SH 或 .SZ 后缀")
	}
	day, err := model.ParseDate(*date)
	if err != nil {
		return errors.New("请独立指定预期业务日 YYYY-MM-DD")
	}
	q := pcf.Query{
		ETF: model.InstrumentID{Market: model.MarketCN, Asset: model.AssetETF, Code: code},
		Day: day, Input: input,
	}
	var source string
	switch market {
	case "SH":
		source, q.ETF.Venue, q.Format = pcf.SSESource, model.VenueXSHG, pcf.SSEXML
	case "SZ":
		source, q.ETF.Venue, q.Format, q.SZRoot = pcf.SZSESource, model.VenueXSHE, pcf.SZSE10, "PCFFile"
	default:
		return errors.New("请明确指定 .SH 或 .SZ 交易场所")
	}
	r, err := queryBulletin(context.Background(), source, q, *online, bulletin)
	if err != nil {
		var at *pcf.Error
		if errors.As(err, &at) {
			return at
		}
		var detail *guanchao.HTTPError
		if errors.As(err, &detail) && detail.StatusCode != 0 {
			return fmt.Errorf("%w，阶段 %s，HTTP 状态码 %d", err, detail.Stage, detail.StatusCode)
		}
		return err
	}
	b := r.Records[0].Value
	count := make(map[pcf.Rule]int)
	var disclosed, virtual int
	for _, component := range b.Components {
		count[component.Rule]++
		if component.Physical != nil && !*component.Physical {
			disclosed++
		}
		if component.Virtual {
			virtual++
		}
	}
	var extra string
	if b.Format == pcf.SZSE10 {
		extra = fmt.Sprintf("。其中仅揭示 %d，虚拟券 %d", disclosed, virtual)
	}
	_, err = fmt.Fprintf(output, "%s %s 业务日 %s 上期日 %s 成分数 %d 禁止 %d 允许 %d 必须 %d 退补 %d%s\n",
		r.Meta.Source, r.Meta.Method, b.Day, b.Previous.Day, b.DeclaredCount,
		count[pcf.Forbidden], count[pcf.Allowed], count[pcf.Required], count[pcf.Refund], extra)
	return err
}

func queryBulletin(ctx context.Context, source string, q pcf.Query, online bool, bulletin string) (model.Result[pcf.Basket], error) {
	sel := guanchao.Selection{Source: source, Method: model.MethodFile, Use: admission.PersonalResearch}
	if bulletin != "" {
		c, err := pcf.NewEFundsClient()
		if err != nil {
			return model.Result[pcf.Basket]{}, err
		}
		sel.Source, sel.Method = pcf.EFundsSource, model.MethodOnline
		return guanchao.Query(ctx, c, pcf.EFundsEndpoint(), sel, pcf.EFundsQuery{ETF: q.ETF, Day: q.Day, BulletinURL: bulletin})
	}
	if online {
		c, err := pcf.NewExchangeClient(source)
		if err != nil {
			return model.Result[pcf.Basket]{}, err
		}
		sel.Method = model.MethodOnline
		return guanchao.Query(ctx, c, pcf.ExchangeEndpoint(), sel, pcf.ExchangeQuery{ETF: q.ETF, Day: q.Day})
	}
	c := guanchao.NewClient()
	if err := pcf.RegisterExchangeFile(c, source); err != nil {
		return model.Result[pcf.Basket]{}, err
	}
	return guanchao.Query(ctx, c, pcf.Endpoint(), sel, q)
}
