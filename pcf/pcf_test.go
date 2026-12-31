package pcf_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/pcf"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// 全部为合成输入。SyntheticFund 是测试私有的根元素名。
const sh21 = `Fundid1=509998
TradingDay=20260112
PreTradingDay=20260109
CreationRedemptionUnit=200000
EstimateCashComponent=-12.50
CashComponent=0
NAVperCU=230000.00
NAV=1.1500
MaxCashRatio=0.25
Recordnum=2
Note=extend=1
TAGTAG
600011|甲|   200|0||||||
000021|乙|100|3|0.02500|0.01300|200.000||||加列
ENDENDEND`

const shXML = `<?xml version="1.0" encoding="UTF-8"?>
<SSEPortfolioCompositionFile>
<FundInstrumentID>509998</FundInstrumentID>
<TradingDay>20260112</TradingDay><PreTradingDay>20260109</PreTradingDay>
<CreationRedemptionUnit>200000</CreationRedemptionUnit>
<EstimatedCashComponent>-12.50</EstimatedCashComponent><PreCashComponent>0</PreCashComponent>
<NAVperCU>230000.00</NAVperCU><NAV>1.1500</NAV>
<MaxCashRatio>0.25</MaxCashRatio><RecordNumber>2</RecordNumber>
<CreationRedemptionMechanism>1</CreationRedemptionMechanism>
<ComponentList>
<Component>
<InstrumentID>600011</InstrumentID><UnderlyingSecurityID>101</UnderlyingSecurityID>
<SubstitutionFlag>1</SubstitutionFlag><Quantity>200</Quantity>
<CreationPremiumRate>0.07</CreationPremiumRate><RedemptionDiscountRate>0.06</RedemptionDiscountRate>
</Component>
<Component>
<InstrumentID>600011</InstrumentID><UnderlyingSecurityID>102</UnderlyingSecurityID>
<SubstitutionFlag>1</SubstitutionFlag><Quantity>100</Quantity>
<CreationPremiumRate>0.02500</CreationPremiumRate><RedemptionDiscountRate>0.01300</RedemptionDiscountRate>
<SubstitutionCashAmount>200.000</SubstitutionCashAmount>
<TestOnly> 乙 &amp; 丙 </TestOnly>
</Component>
</ComponentList>
</SSEPortfolioCompositionFile>`

const szXML = `<SyntheticFund xmlns="http://ts.szse.cn/Fund">
<Version>1.0</Version><SecurityID>159987</SecurityID><SecurityIDSource>102</SecurityIDSource>
<TradingDay>20260112</TradingDay><PreTradingDay>20260108</PreTradingDay>
<CreationRedemptionUnit>200000.00</CreationRedemptionUnit>
<EstimateCashComponent>-12.50</EstimateCashComponent><CashComponent>0</CashComponent>
<NAVperCU>230000.00</NAVperCU><NAV>1.1500</NAV>
<MaxCashRatio>0.25</MaxCashRatio><RecordNum>2</RecordNum><TotalRecordNum>3</TotalRecordNum>
<Components>
<Component>
<UnderlyingSecurityID>000055</UnderlyingSecurityID><UnderlyingSecurityIDSource>102</UnderlyingSecurityIDSource>
<SubstituteFlag>0</SubstituteFlag><ComponentShare>300.00</ComponentShare>
</Component>
<Component>
<UnderlyingSecurityID>000055</UnderlyingSecurityID><UnderlyingSecurityIDSource>106</UnderlyingSecurityIDSource>
<SubstituteFlag>1</SubstituteFlag><ComponentShare>100.00</ComponentShare>
<PremiumRatio>0.05</PremiumRatio><DiscountRatio>0.01000</DiscountRatio>
</Component>
<Component>
<UnderlyingSecurityID>159900</UnderlyingSecurityID><UnderlyingSecurityIDSource>102</UnderlyingSecurityIDSource>
<SubstituteFlag>2</SubstituteFlag><CreationCashSubstitute>301.5800</CreationCashSubstitute>
<RedemptionCashSubstitute>0.0000</RedemptionCashSubstitute>
</Component>
</Components>
</SyntheticFund>`

func query(f pcf.Format, data string) pcf.Query {
	q := pcf.Query{Day: "2026-01-12", Input: strings.NewReader(data), Format: f,
		ETF: model.InstrumentID{Market: "CN", Venue: model.VenueXSHG, Asset: model.AssetETF, Code: "509998"}}
	if f == pcf.SZSE10 {
		q.ETF.Venue, q.ETF.Code, q.SZRoot = model.VenueXSHE, "159987", "SyntheticFund"
	}
	return q
}

func parse(t *testing.T, q pcf.Query) pcf.Basket {
	t.Helper()
	b, err := pcf.Read(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if b.Day != q.Day || b.ETF != q.ETF || b.Format != q.Format || b.DeclaredCount != len(b.Components) ||
		b.CreationRedemptionUnit.Unit != model.UnitFundShare || b.CreationRedemptionUnit.Number.Cmp(model.DecimalFromInt(200000)) != 0 ||
		b.Previous.Cash.Number.Sign() != 0 || b.Previous.NAV.Number.String() != "1.1500" || b.Previous.NAVperCU.Number.String() != "230000.00" ||
		b.EstimatedCash.Number.String() != "-12.50" || b.EstimatedCash.Currency != model.CurrencyCNY || b.MaxCashRatio.Unit != model.UnitRatio {
		t.Fatal("日期、数值、精度、单位或身份不符")
	}
	if _, err := json.Marshal(b); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestShanghaiText(t *testing.T) {
	raw, err := simplifiedchinese.GBK.NewEncoder().String(strings.ReplaceAll(sh21, "\n", "\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	q := query(pcf.SSE21, raw)
	q.Encoding = table.GBK
	b := parse(t, q)
	a, c := b.Components[0], b.Components[1]
	if b.Header["Note"] != "extend=1" || b.Previous.Day != "2026-01-09" || a.Rule != pcf.Forbidden || a.Venue != "" ||
		a.Fields["Quantity"] != "   200" || a.Quantity.String() != "200" || a.Cash.Missing != model.MissingEmpty ||
		c.Rule != pcf.Refund || c.Flag != "3" || c.Name != "乙" || c.Cash.Number.String() != "200.000" || c.Fields["Extra11"] != "加列" {
		t.Fatal("2.1 列、原文、编码或退补规则不符")
	}
	for _, flag := range []string{"2", "4", "6", "8"} {
		s := strings.Replace(sh21, "|3|0.02500|0.01300|", "|"+flag+"|||", 1)
		if parse(t, query(pcf.SSE21, s)).Components[1].Rule != pcf.Required {
			t.Fatal(flag)
		}
	}
}

func TestShanghaiXML(t *testing.T) {
	b := parse(t, query(pcf.SSEXML, shXML))
	a, c := b.Components[0], b.Components[1]
	if a.Flag != c.Flag || a.Rule != pcf.Allowed || c.Rule != pcf.Refund || a.Code != c.Code || a.Venue == c.Venue ||
		c.Fields["TestOnly"] != " 乙 & 丙 " || a.Cash.Number != nil || c.Cash.Number.String() != "200.000" ||
		c.Premium.Number.String() != "0.02500" || c.Discount.Number.String() != "0.01300" {
		t.Fatal("XML 同码跨市场或退补口径不符")
	}
	cash := strings.NewReplacer("Mechanism>1", "Mechanism>0", "<Quantity>200", "<SubstitutionCashAmount>10</SubstitutionCashAmount><Quantity>200").Replace(shXML)
	if parse(t, query(pcf.SSEXML, cash)).Components[0].Rule != pcf.Refund {
		t.Fatal("现金申赎模式误判")
	}
}

func TestShanghaiXMLFieldPresence(t *testing.T) {
	const rates = "<CreationPremiumRate>0.07</CreationPremiumRate><RedemptionDiscountRate>0.06</RedemptionDiscountRate>"
	withoutRates := strings.Replace(shXML, rates, "", 1)
	forbidden := strings.Replace(withoutRates, "<SubstitutionFlag>1", "<SubstitutionFlag>0", 1)
	required := strings.Replace(withoutRates, "<SubstitutionFlag>1",
		"<SubstitutionCashAmount>0.000</SubstitutionCashAmount><SubstitutionFlag>2", 1)
	missing := parse(t, query(pcf.SSEXML, forbidden)).Components[0].Cash
	zero := parse(t, query(pcf.SSEXML, required)).Components[0].Cash
	if missing.Number != nil || missing.Missing != model.MissingEmpty || zero.Number == nil || zero.Number.String() != "0.000" {
		t.Fatal("未提供的替代金额与明示为零的金额应有区别")
	}

	for _, tc := range []struct {
		name, input, from, to, field string
		component                    int
	}{
		{"可选头字段自闭合", shXML, "<PreCashComponent>0</PreCashComponent>", "<PreCashComponent/>", "PreCashComponent", 0},
		{"可选头字段仅空白", shXML, "230000.00", " &#9; ", "NAVperCU", 0},
		{"头部空扩展", shXML, "<ComponentList>", "<PrivateExtension/><ComponentList>", "field", 0},
		{"成分空扩展", shXML, "<TestOnly>", "<PrivateExtension> </PrivateExtension><TestOnly>", "field", 2},
		{"未启用头字段填零", shXML, "<ComponentList>", "<RTGSFlag>0</RTGSFlag><ComponentList>", "RTGSFlag", 0},
		{"未启用成分字段", shXML, "<TestOnly>", "<BuyorSelltoOpen>1</BuyorSelltoOpen><TestOnly>", "BuyorSelltoOpen", 2},
		{"实物允许替代但留空金额", shXML, "<Quantity>200", "<SubstitutionCashAmount/><Quantity>200", "SubstitutionCashAmount", 1},
		{"禁止替代仍填零", forbidden, "<Quantity>200", "<SubstitutionCashAmount>0</SubstitutionCashAmount><Quantity>200", "SubstitutionCashAmount", 1},
		{"禁止替代仍有空溢价", forbidden, "<Quantity>200", "<CreationPremiumRate> </CreationPremiumRate><Quantity>200", "CreationPremiumRate", 1},
		{"必须替代仍填折价", required, "<Quantity>200", "<RedemptionDiscountRate>0</RedemptionDiscountRate><Quantity>200", "RedemptionDiscountRate", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			line := 1 + strings.Count(tc.input[:strings.Index(tc.input, tc.from)], "\n")
			raw := strings.Replace(tc.input, tc.from, tc.to, 1)
			b, err := pcf.Read(context.Background(), query(pcf.SSEXML, raw))
			var at *pcf.Error
			if !errors.Is(err, model.ErrData) || !errors.As(err, &at) || at.Field != tc.field ||
				at.Line != line || at.Component != tc.component || len(b.Components) != 0 {
				t.Fatalf("应拒绝整份篮子并定位到第 %d 行 %s，实际 %v", line, tc.field, err)
			}
			if tc.field == "field" {
				data, err := json.Marshal(at)
				if err != nil || strings.Contains(fmt.Sprintf("%v %#v %s", at, at, data), "PrivateExtension") {
					t.Fatal("诊断不得包含扩展标签名")
				}
			}
		})
	}
}

func TestShenzhenXML(t *testing.T) {
	b := parse(t, query(pcf.SZSE10, szXML))
	a, c, v := b.Components[0], b.Components[1], b.Components[2]
	if b.Previous.Day != "2026-01-08" || b.DeclaredCount != 3 || *b.ShenzhenCount != 2 || !*a.Physical || *c.Physical ||
		a.Rule != pcf.Forbidden || c.Rule != pcf.Allowed || c.Venue != model.VenueBJSE || c.Quantity.String() != "100.00" ||
		!v.Virtual || v.Rule != pcf.Required || v.Quantity != nil || v.Cash.Number != nil ||
		v.CreationCash.Number.String() != "301.5800" || v.RedemptionCash.Number.Sign() != 0 {
		t.Fatal("深市数量、估值日、实物对价、虚拟券或双向金额不符")
	}
}

func TestInvalidFile(t *testing.T) {
	for _, test := range []struct {
		name                   string
		format                 pcf.Format
		input, from, to, field string
	}{
		{"错日", pcf.SSE21, sh21, "20260112", "20260113", "TradingDay"},
		{"错产品", pcf.SSE21, sh21, "509998", "509999", "Fundid1"},
		{"同日估值", pcf.SSEXML, shXML, "20260109", "20260112", "PreTradingDay"},
		{"截断", pcf.SSE21, sh21, "200.000||||加列", "200.000||", "Reserved"},
		{"无尾标记", pcf.SSE21, sh21, "ENDENDEND", "", "ENDENDEND"},
		{"重复", pcf.SSE21, sh21, "000021", "600011", "InstrumentID"},
		{"少列金额", pcf.SSE21, sh21, "200.000", "", "SubstitutionCashAmount"},
		{"错总数", pcf.SZSE10, szXML, "TotalRecordNum>3", "TotalRecordNum>2", "TotalRecordNum"},
		{"错本市场数", pcf.SZSE10, szXML, "RecordNum>2", "RecordNum>3", "RecordNum"},
		{"虚拟券替代", pcf.SZSE10, szXML, "SubstituteFlag>2", "SubstituteFlag>0", "SubstituteFlag"},
		{"赎回金额缺失", pcf.SZSE10, szXML, "0.0000", "", "RedemptionCashSubstitute"},
		{"未识别市场", pcf.SSEXML, shXML, ">101<", ">104<", "UnderlyingSecurityID"},
		{"XML截断", pcf.SSEXML, shXML, "</SSEPortfolioCompositionFile>", "", "xml"},
		{"重复头字段", pcf.SSEXML, shXML, "</TradingDay>", "</TradingDay><TradingDay>20260110</TradingDay>", "field"},
		{"非公告文件", pcf.SSEXML, shXML, "SSEPortfolioCompositionFile", "ETFConfirmation", "root"},
		{"错市场", pcf.SZSE10, szXML, ">102<", ">101<", "SecurityIDSource"},
		{"版本不匹配", pcf.SZSE10, szXML, ">1.0<", ">2.0<", "Version"},
		{"错命名空间", pcf.SZSE10, szXML, "ts.szse.cn", "example.invalid", "root"},
		{"错误替代标记", pcf.SSEXML, shXML, "SubstitutionFlag>1", "SubstitutionFlag>3", "SubstitutionFlag"},
		{"深市误用沪市标记", pcf.SZSE10, szXML, "SubstituteFlag>1", "SubstituteFlag>7", "SubstituteFlag"},
		{"非整数份额", pcf.SZSE10, szXML, "200000.00", "200000.99", "CreationRedemptionUnit"},
		{"缺标记", pcf.SSE21, sh21, "|3|", "||", "SubstitutionFlag"},
		{"沪市版本不明", pcf.SSE21, sh21, "Note=extend=1", "Version=9", "Version"},
		{"无比例", pcf.SSEXML, shXML, "0.07", "", "CreationPremiumRate"},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := strings.Replace(test.input, test.from, test.to, 1)
			b, err := pcf.Read(context.Background(), query(test.format, data))
			var at *pcf.Error
			if !errors.As(err, &at) || at.Line < 1 || at.Field != test.field || len(b.Components) != 0 {
				t.Fatalf("期望 %s 定位错误且无可用篮子，实际 %v", test.field, err)
			}
		})
	}
}

func TestClient(t *testing.T) {
	ctx := context.Background()
	c := guanchao.NewClient()
	if err := pcf.Register(c, "local-pcf"); err != nil {
		t.Fatal(err)
	}
	sel := guanchao.Selection{Source: "local-pcf", Method: model.MethodFile}
	q := query(pcf.SZSE10, szXML)
	result, err := guanchao.Query(ctx, c, pcf.Endpoint(), sel, q)
	if err != nil || result.Meta.Method != model.MethodFile || result.Meta.Coverage.Dates.Start != q.Day ||
		len(result.Records) != 1 || result.Records[0].Value.ETF != q.ETF {
		t.Fatal(err)
	}
	broken := strings.Replace(sh21, "|3|", "|private-marker|", 1)
	r, err := guanchao.Query(ctx, c, pcf.Endpoint(), sel, query(pcf.SSE21, broken))
	var at *pcf.Error
	if len(r.Records) > 0 || !errors.Is(err, model.ErrData) || !errors.As(err, &at) || at.Component != 2 || at.Line != 14 ||
		at.UnknownFlag() != "private-marker" || strings.Contains(fmt.Sprintf("%v %#v %#v", err, at, *at), "private-marker") {
		t.Fatalf("未知标记应可在进程内定位并避免日志外泄 %v", err)
	}
	q = query(pcf.SSEXML, shXML)
	q.ETF.Venue = model.VenueXSHE
	if _, err := guanchao.Query(ctx, c, pcf.Endpoint(), sel, q); !errors.Is(err, model.ErrInvalidRequest) || q.Input.(*strings.Reader).Len() != len(shXML) {
		t.Fatal("格式和场所冲突应在读取前拒绝")
	}
}

func TestExchangeFile(t *testing.T) {
	c := guanchao.NewClient()
	ctx := context.Background()
	if err := pcf.RegisterExchangeFile(c, "other"); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("内置公告不能选择自定义来源", err)
	}
	for _, tc := range []struct {
		source string
		format pcf.Format
		xml    string
		first  pcf.Rule
	}{
		{pcf.SSESource, pcf.SSEXML, shXML, pcf.Allowed},
		{pcf.SZSESource, pcf.SZSE10, strings.ReplaceAll(szXML, "SyntheticFund", "PCFFile"), pcf.Forbidden},
	} {
		if err := pcf.Register(c, tc.source); !errors.Is(err, model.ErrUnsupported) {
			t.Fatal("自定义读取器不能占用内置公告来源", err)
		}
		if err := pcf.RegisterExchangeFile(c, tc.source); err != nil {
			t.Fatal(err)
		}
		q := query(tc.format, tc.xml)
		if tc.format == pcf.SZSE10 {
			q.SZRoot = "PCFFile"
		}
		sel := guanchao.Selection{Source: tc.source, Method: model.MethodFile}
		reject := func(q pcf.Query, want error) {
			t.Helper()
			input := q.Input.(*strings.Reader)
			before := input.Len()
			if _, err := guanchao.Query(ctx, c, pcf.Endpoint(), sel, q); !errors.Is(err, want) || input.Len() != before {
				t.Fatalf("%s 应在读入前拒绝 %v，返回 %v", tc.source, want, err)
			}
		}
		reject(q, model.ErrUnauthorized)
		sel.Use = admission.PersonalCalendar
		reject(q, model.ErrUnauthorized)
		sel.Use = admission.PersonalResearch
		sel.Method = model.MethodOnline
		reject(q, model.ErrUnsupported)
		sel.Method = model.MethodFile
		if tc.source == pcf.SSESource {
			reject(query(pcf.SSE21, sh21), model.ErrUnsupported)
			reject(query(pcf.SSEDefinitionXML, definition), model.ErrUnsupported)
			other := query(pcf.SZSE10, tc.xml)
			other.SZRoot = "PCFFile"
			reject(other, model.ErrUnsupported)
		} else {
			reject(query(pcf.SZSE10, szXML), model.ErrUnsupported)
			reject(query(pcf.SSEXML, shXML), model.ErrUnsupported)
		}
		r, err := guanchao.Query(ctx, c, pcf.Endpoint(), sel, q)
		if err != nil || r.Meta.Source != tc.source || r.Meta.Method != model.MethodFile || len(r.Records) != 1 ||
			r.Records[0].Value.Components[0].Rule != tc.first {
			t.Fatal(tc.source, err)
		}
	}
}

func TestOptionalFields(t *testing.T) {
	data := strings.NewReplacer("<PreCashComponent>0</PreCashComponent>", "", "<NAVperCU>230000.00</NAVperCU>", "").Replace(shXML)
	b, err := pcf.Read(context.Background(), query(pcf.SSEXML, data))
	if err != nil || b.Previous.Day != "2026-01-09" || b.Previous.Cash.Missing != model.MissingEmpty || b.Previous.NAVperCU.Number != nil {
		t.Fatal(err)
	}
	physical := strings.NewReplacer(">106<", ">101<", "<SubstituteFlag>1", "<PhysicalCreationRedemption>Y</PhysicalCreationRedemption><SubstituteFlag>1").Replace(szXML)
	if !*parse(t, query(pcf.SZSE10, physical)).Components[1].Physical {
		t.Fatal("非深市行显式指定实物对价应覆盖默认值")
	}
	q := query(pcf.SZSE10, szXML)
	q.SZRoot = ""
	if _, err := pcf.Read(context.Background(), q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("根名须独立指定")
	}
}

func TestUnusedMarketColumn(t *testing.T) {
	data := strings.NewReplacer("200|0||||||", "200|0||||101||", "200.000||||", "200.000|102|||").Replace(sh21)
	b := parse(t, query(pcf.SSE21, data))
	for i, c := range b.Components {
		if c.Venue != "" || c.MarketID != "" || c.Fields["UnderlyingSecurityID"] != []string{"101", "102"}[i] {
			t.Fatal("未启用的市场列应只保留原文")
		}
	}
	_, err := pcf.Read(context.Background(), query(pcf.SSE21, strings.Replace(data, "000021", "600011", 1)))
	var at *pcf.Error
	if !errors.As(err, &at) || at.Component != 2 || at.Field != "InstrumentID" {
		t.Fatal("未启用的列不能区分同码成分", err)
	}
}

func TestXMLAttributes(t *testing.T) {
	const xsi = `xmlns:s="http://www.w3.org/2001/XMLSchema-instance"`
	sh := strings.Replace(shXML, "<SSEPortfolioCompositionFile>", `<SSEPortfolioCompositionFile `+xsi+` s:noNamespaceSchemaLocation="synthetic.xsd">`, 1)
	sz := strings.Replace(szXML, "<SyntheticFund ", `<SyntheticFund `+xsi+` s:schemaLocation="http://ts.szse.cn/Fund synthetic.xsd" `, 1)
	parse(t, query(pcf.SSEXML, sh))
	parse(t, query(pcf.SZSE10, sz))

	for _, tc := range []struct {
		name, from, to string
		component      int
	}{
		{"版本", "<SSEPortfolioCompositionFile>", `<SSEPortfolioCompositionFile version="99">`, 0},
		{"币种", "<NAV>", `<NAV currency="USD">`, 0},
		{"列表", "<ComponentList>", `<ComponentList schemaLocation="other">`, 0},
		{"成分", "<Component>", `<Component rule="other">`, 1},
		{"扩展", "<TestOnly>", `<TestOnly xmlns:e="urn:extension" e:schemaLocation="private">`, 2},
		{"非位置属性", "<Quantity>", `<Quantity ` + xsi + ` s:nil="true">`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			line := 1 + strings.Count(shXML[:strings.Index(shXML, tc.from)], "\n")
			raw := strings.Replace(shXML, tc.from, tc.to, 1)
			b, err := pcf.Read(context.Background(), query(pcf.SSEXML, raw))
			var at *pcf.Error
			if !errors.As(err, &at) || at.Field != "attribute" || at.Line != line || at.Component != tc.component || len(b.Components) != 0 {
				t.Fatal("应定位到不支持的属性所在元素", err)
			}
		})
	}
}
