package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/admission"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/pcf"
)

func exchange(args []string, input io.Reader, output io.Writer) error {
	fs := flag.NewFlagSet("pcf", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	research := fs.Bool("research", false, "本人有权将手动取得的 XML 用于个人非商业研究")
	symbol := fs.String("symbol", "", "已核实的 ETF 交易代码和场所，如 510300.SH 或 159949.SZ")
	date := fs.String("day", "", "预期业务日 YYYY-MM-DD")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || !*research {
		return errors.New("用法 pcf -research -symbol 510300.SH -day YYYY-MM-DD < file.xml。仅在确认有权用于个人非商业研究后传入 -research")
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
	c := guanchao.NewClient()
	if err := pcf.RegisterExchangeFile(c, source); err != nil {
		return err
	}
	sel := guanchao.Selection{Source: source, Method: model.MethodFile, Use: admission.PersonalResearch}
	r, err := guanchao.Query(context.Background(), c, pcf.Endpoint(), sel, q)
	if err != nil {
		var at *pcf.Error
		if errors.As(err, &at) {
			return at
		}
		return err
	}
	b := r.Records[0].Value
	count := make(map[pcf.Rule]int)
	for _, component := range b.Components {
		count[component.Rule]++
	}
	_, err = fmt.Fprintln(output, r.Meta.Source, "业务日", b.Day, "上期日", b.Previous.Day, "成分数", b.DeclaredCount,
		"禁止", count[pcf.Forbidden], "允许", count[pcf.Allowed], "必须", count[pcf.Required], "退补", count[pcf.Refund])
	return err
}
