// 默认用自编沪市 XML 示范。核对交易所文件时默认读标准输入，显式指定 -online 才直连。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/pcf"
)

const sample = `<SSEPortfolioCompositionFile>
  <FundInstrumentID>509907</FundInstrumentID>
  <TradingDay>20250707</TradingDay><PreTradingDay>20250704</PreTradingDay>
  <EstimatedCashComponent>-84.51</EstimatedCashComponent><PreCashComponent>0.75</PreCashComponent>
  <NAVperCU>105000.00</NAVperCU><NAV>1.0500</NAV>
  <CreationRedemptionUnit>100000</CreationRedemptionUnit><MaxCashRatio>0.50</MaxCashRatio>
  <CreationRedemptionMechanism>1</CreationRedemptionMechanism><RecordNumber>2</RecordNumber>
  <ComponentList>
    <Component>
      <InstrumentID>600077</InstrumentID><Quantity>500</Quantity>
      <UnderlyingSecurityID>101</UnderlyingSecurityID><SubstitutionFlag>0</SubstitutionFlag>
    </Component>
    <Component>
      <InstrumentID>000088</InstrumentID><Quantity>200</Quantity>
      <UnderlyingSecurityID>102</UnderlyingSecurityID><SubstitutionFlag>1</SubstitutionFlag>
      <CreationPremiumRate>0.04</CreationPremiumRate><RedemptionDiscountRate>0.03</RedemptionDiscountRate>
      <SubstitutionCashAmount>890.000</SubstitutionCashAmount>
    </Component>
  </ComponentList>
</SSEPortfolioCompositionFile>`

func main() {
	if len(os.Args) > 1 {
		if err := exchange(os.Args[1:], os.Stdin, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	client := guanchao.NewClient()
	if err := pcf.Register(client, "own-pcf"); err != nil {
		log.Fatal(err)
	}
	selection := guanchao.Selection{Source: "own-pcf", Method: model.MethodFile}
	q := pcf.Query{
		ETF: model.InstrumentID{Market: "CN", Venue: model.VenueXSHG, Asset: model.AssetETF, Code: "509907"},
		Day: "2025-07-07", Format: pcf.SSEXML, Input: strings.NewReader(sample),
	}
	result, err := guanchao.Query(context.Background(), client, pcf.Endpoint(), selection, q)
	if err != nil {
		log.Fatal(err)
	}
	basket := result.Records[0].Value
	fmt.Println(basket.Day, "申赎单位（份）", basket.CreationRedemptionUnit.Number, "预估现金（元）", basket.EstimatedCash.Number)
	fmt.Println(basket.Previous.Day, "每份净值（元）", basket.Previous.NAV.Number, "现金差额（元）", basket.Previous.Cash.Number)
	for _, c := range basket.Components {
		fmt.Println(c.Venue, c.Code, c.Quantity, c.Flag, c.Rule)
	}
	q.Input = strings.NewReader(strings.Replace(sample, "<SubstitutionFlag>1", "<SubstitutionFlag>9", 1))
	_, err = pcf.Read(context.Background(), q)
	var at *pcf.Error
	if !errors.As(err, &at) {
		log.Fatal("未定位错误")
	}
	fmt.Println("异常样例", at.Line, at.Field, at.Problem)
}
