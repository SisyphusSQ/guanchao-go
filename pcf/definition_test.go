package pcf_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/pcf"
)

// 自编表 5 定义文件。身份字段只用便于检查泄露的假文本。
const definition = `<ETFDefinition>
<Version>00000007</Version>
<FundInstrumentID>509998</FundInstrumentID>
<InvestorAccountID>secret-account</InvestorAccountID><PBUID>secret-unit</PBUID>
<FundName>测试基金</FundName><CreationRedemptionUnit>200000</CreationRedemptionUnit>
<TradingDay>20260112</TradingDay><PreTradingDay>20260109</PreTradingDay>
<NAVperCU>230000.00</NAVperCU><NAV>1.1500</NAV><PreCashComponent>0</PreCashComponent>
<CashDividend>0</CashDividend><EstimatedCashComponent>-12.50</EstimatedCashComponent>
<MaxCashRatio>0.25</MaxCashRatio><PublishIOPVFlag>B</PublishIOPVFlag>
<CreationRedemptionSwitch>1</CreationRedemptionSwitch><CreationRedemptionMechanism>1</CreationRedemptionMechanism>
<RecordNumber>4</RecordNumber><NetCreationLimitPerAcct>600000</NetCreationLimitPerAcct>
<ComponentList>
<Component>
<InstrumentID>600001</InstrumentID><Quantity>100</Quantity><SubstitutionFlag>0</SubstitutionFlag>
<UnderlyingSecurityID>101</UnderlyingSecurityID>
</Component>
<Component>
<InstrumentID>600002</InstrumentID><Quantity>200</Quantity><SubstitutionFlag>1</SubstitutionFlag>
<CreationPremiumRate>0.12</CreationPremiumRate><RedemptionDiscountRate>0.08</RedemptionDiscountRate>
<UnderlyingSecurityID>101</UnderlyingSecurityID>
</Component>
<Component>
<InstrumentID>000003</InstrumentID><Quantity>400</Quantity><SubstitutionFlag>1</SubstitutionFlag>
<CreationPremiumRate>0.09</CreationPremiumRate><RedemptionDiscountRate>0.05</RedemptionDiscountRate>
<SubstitutionCashAmount>120.000</SubstitutionCashAmount><UnderlyingSecurityID>102</UnderlyingSecurityID>
</Component>
<Component>
<ISINCode>TEST00000004</ISINCode><InstrumentID>600004</InstrumentID>
<Quantity>300</Quantity><SubstitutionFlag>2</SubstitutionFlag>
<SubstitutionCashAmount>60.00</SubstitutionCashAmount><UnderlyingSecurityID>101</UnderlyingSecurityID>
</Component>
</ComponentList>
</ETFDefinition>`

func TestShanghaiDefinition(t *testing.T) {
	b := parse(t, query(pcf.SSEDefinitionXML, definition))
	if b.XMLRoot != "ETFDefinition" || b.Header["Version"] != "00000007" || b.Mechanism != "1" ||
		b.Header["NetCreationLimitPerAcct"] != "600000" || b.Header["CashDividend"] != "0" ||
		b.Components[3].Fields["ISINCode"] != "TEST00000004" {
		t.Fatal("传递序号或业务字段未保留")
	}
	for i, rule := range []pcf.Rule{pcf.Forbidden, pcf.Allowed, pcf.Refund, pcf.Required} {
		if b.Components[i].Rule != rule {
			t.Errorf("成分 %d 应为 %s", i+1, rule)
		}
	}
	out, err := json.Marshal(b)
	if err != nil || strings.Contains(string(out), "secret-") || strings.Contains(string(out), "InvestorAccountID") ||
		strings.Contains(string(out), "PBUID") {
		t.Fatal("定义文件返回了申赎账户、交易单元或无法编码")
	}
	// 已删除这两项身份信息的原件也可离线对账。
	parse(t, query(pcf.SSEDefinitionXML, strings.Replace(definition,
		"<InvestorAccountID>secret-account</InvestorAccountID><PBUID>secret-unit</PBUID>", "", 1)))
}

func TestShanghaiDefinitionErrors(t *testing.T) {
	for _, tc := range []struct {
		name, before, after, field string
		component                  int
		kind                       model.ErrorKind
	}{
		{"漏序号", "<Version>00000007</Version>", "", "Version", 0, model.ErrData},
		{"零序号", "00000007", "0", "Version", 0, model.ErrData},
		{"超长序号", "00000007", "123456789", "Version", 0, model.ErrData},
		{"误用接口版本", "00000007", "2.4", "Version", 0, model.ErrData},
		{"重复交易单元", "</PBUID>", "</PBUID><PBUID>secret-copy</PBUID>", "field", 0, model.ErrParse},
		{"空账户", "secret-account", "  ", "InvestorAccountID", 0, model.ErrData},
		{"未知头字段", "<FundName>", "<PrivateTag>secret-id</PrivateTag><FundName>", "field", 0, model.ErrParse},
		{"身份字段错层", "<ISINCode>", "<PBUID>secret-copy</PBUID><ISINCode>", "field", 4, model.ErrParse},
		{"禁止行填金额", "</Quantity>", "</Quantity><SubstitutionCashAmount>0</SubstitutionCashAmount>", "SubstitutionCashAmount", 1, model.ErrData},
		{"未知替代标记", ">0</SubstitutionFlag>", ">8</SubstitutionFlag>", "SubstitutionFlag", 1, model.ErrData},
		{"业务日不符", "20260112", "20260113", "TradingDay", 0, model.ErrData},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := query(pcf.SSEDefinitionXML, strings.Replace(definition, tc.before, tc.after, 1))
			b, err := pcf.Read(context.Background(), q)
			var at *pcf.Error
			if !errors.Is(err, tc.kind) || !errors.As(err, &at) || at.Field != tc.field || at.Component != tc.component ||
				at.Line < 1 || len(b.Header) != 0 || len(b.Components) != 0 {
				t.Fatalf("错误定位或整单拒绝不符 %v", err)
			}
			if strings.Contains(err.Error(), "secret-") || strings.Contains(err.Error(), "PrivateTag") {
				t.Fatal("错误泄露私有信息")
			}
		})
	}
	for _, q := range []pcf.Query{query(pcf.SSEXML, definition), query(pcf.SSEDefinitionXML, shXML)} {
		_, err := pcf.Read(context.Background(), q)
		var at *pcf.Error
		if !errors.As(err, &at) || at.Field != "root" {
			t.Errorf("不应混读沪市两种 XML，得到 %v", err)
		}
	}
}
