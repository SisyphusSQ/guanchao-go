package pcf

import (
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"strings"
)

// 只接受指定格式的单层标量字段和一张成分表，不解析外部实体或确认文件。
func (d *document) xml(ctx context.Context, raw []byte, q Query) error {
	root, list := "SSEPortfolioCompositionFile", "ComponentList"
	switch q.Format {
	case SSEDefinitionXML:
		root = "ETFDefinition"
	case SZSE10:
		root, list = q.SZRoot, "Components"
	}
	decoder := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(raw, []byte("\uFEFF"))))
	var namespace string
	var inRoot, hasList, inList bool
	var component *row
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		line, _ := decoder.InputPos()
		tok, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			line, _ = decoder.InputPos()
			return syntax(line, len(d.rows), "xml", "XML 无效或截断")
		}
		switch t := tok.(type) {
		case xml.StartElement:
			for _, attr := range t.Attr {
				if !xmlMetadata(attr.Name) {
					index := 0
					if component != nil {
						index = component.index
					} else if inList {
						index = len(d.rows) + 1
					}
					return syntax(line, index, "attribute", "不支持该元素的业务属性")
				}
			}
			switch {
			case !inRoot:
				if d.root != "" || t.Name.Local != root || q.Format == SZSE10 && t.Name.Space != "http://ts.szse.cn/Fund" {
					return syntax(line, 0, "root", "根元素或命名空间与所选格式不符")
				}
				inRoot, d.root, namespace, d.header.line = true, root, t.Name.Space, line
			case t.Name.Space != namespace:
				return syntax(line, len(d.rows), "xml", "子元素命名空间不符")
			case component != nil:
				if err := component.scalar(decoder, t, line, q.Format); err != nil {
					return err
				}
			case inList:
				if len(d.rows) >= 9999 {
					return syntax(line, len(d.rows)+1, list, "成分行数超出版本上限")
				}
				if t.Name.Local != "Component" {
					return syntax(line, len(d.rows)+1, "Component", "成分行结构不符")
				}
				d.rows = append(d.rows, newRow(line, len(d.rows)+1))
				component = &d.rows[len(d.rows)-1]
			case t.Name.Local == list:
				if hasList {
					return syntax(line, 0, list, "成分列表重复")
				}
				hasList, inList = true, true
			default:
				if err := d.header.scalar(decoder, t, line, q.Format); err != nil {
					return err
				}
			}
		case xml.EndElement: // 解码器已核对开始和结束标签；标量结束标签由 scalar 消费。
			switch {
			case component != nil:
				component = nil
			case inList:
				inList = false
			default:
				inRoot = false
			}
		case xml.CharData:
			if len(bytes.TrimSpace(t)) > 0 {
				return syntax(line, len(d.rows), "xml", "字段外存在文本")
			}
		case xml.Directive:
			return syntax(line, 0, "xml", "不支持 XML 指令")
		}
	}
	if !hasList {
		return syntax(d.header.line, 0, list, "缺少成分列表")
	}
	return nil
}

func (r row) scalar(decoder *xml.Decoder, start xml.StartElement, line int, format Format) error {
	name := start.Name.Local
	private := format == SSEDefinitionXML && r.index == 0 && (name == "InvestorAccountID" || name == "PBUID")
	if format == SSEDefinitionXML && !private && !r.definitionField(name) {
		return syntax(line, r.index, "field", "定义文件含未识别或层级不符的字段")
	}
	var value strings.Builder
	var privateText bool
	for {
		token, err := decoder.Token()
		if err != nil {
			return syntax(line, r.index, "field", "字段截断或 XML 无效")
		}
		switch t := token.(type) {
		case xml.CharData:
			if !private {
				value.Write(t)
			} else if len(bytes.TrimSpace(t)) > 0 {
				privateText = true
			}
		case xml.EndElement:
			if private {
				// 仅记位置以检查重复，不复制账户或交易单元文本到业务字段。
				if _, exists := r.lines[name]; exists {
					return syntax(line, r.index, "field", "重复字段")
				}
				r.lines[name] = line
				if !privateText {
					return r.invalid(name, "空字段须省略 XML 标签")
				}
				return nil
			}
			if err := r.put(name, value.String(), line); err != nil || !format.shanghaiXML() {
				return err
			}
			return r.checkSSEField(name)
		case xml.Comment:
		default:
			return syntax(line, r.index, "field", "字段须为单层文本")
		}
	}
}

// IS118 表 5 定义文件只交付已识别的业务字段。未知扩展可能包含私有信息，
// 拒绝整份输入，避免把新字段当作公开数据或静默丢弃。账户类限额不含账户身份。
func (r row) definitionField(name string) bool {
	if r.index == 0 {
		switch name {
		case "Version", "ISINCode", "FundInstrumentID", "FundName", "FundCompanyName", "UnderlyingIndex",
			"UnderlyingIndexISINCode", "CreationRedemptionUnit", "TradingDay", "PreTradingDay", "NAVperCU",
			"NAV", "PreCashComponent", "CashDividend", "EstimatedCashComponent", "MaxCashRatio",
			"CreationLimit", "RedemptionLimit", "PublishIOPVFlag", "CreationRedemptionSwitch",
			"CreationRedemptionMechanism", "RecordNumber", "NetCreationLimit", "NetRedemptionLimit",
			"NetCreationLimitPerAcct", "NetRedemptionLimitPerAcct", "CreationLimitPerAcct", "RedemptionLimitPerAcct":
			return true
		}
	} else {
		switch name {
		case "ISINCode", "InstrumentID", "InstrumentName", "Quantity", "SubstitutionFlag", "CreationPremiumRate",
			"RedemptionDiscountRate", "SubstitutionCashAmount", "UnderlyingSecurityID":
			return true
		}
	}
	return false
}

// IS118 §2.3.2.4（2）规定沪市 XML 空字段须省略标签。表 5 和表 9 另列未启用字段，
// 即使填了零也不能视作普通扩展。申赎模式和替代标志的条件约束在整行读完后判断。
func (r row) checkSSEField(name string) error {
	switch name {
	case "AllCashFlag", "AllCashAmount", "AllCashPremiumRate", "AllCashDiscountRate", "RTGSFlag", "BuyorSelltoOpen":
		return r.invalid(name, "沪市公告未启用该字段")
	}
	if r.get(name) != "" {
		return nil
	}
	// 先用原名定位起始行。扩展字段的标签可能包含私有信息，诊断只保留已知别名。
	err := r.invalid(name, "空字段须省略 XML 标签")
	n := SSEXML.fields()
	switch name {
	case n.etf, n.count, n.estimate, n.previous, "Version", "CreationRedemptionMechanism",
		"TradingDay", "PreTradingDay", "CreationRedemptionUnit", "MaxCashRatio", "NAVperCU", "NAV":
		return err
	case n.code, n.name, n.market, n.quantity, n.flag, n.premium, n.discount, "SubstitutionCashAmount":
		return err
	}
	err.Field = "field"
	return err
}

// 按展开后的名称识别结构属性。仅容许声明，不访问其指向的 schema。
func xmlMetadata(n xml.Name) bool {
	switch n.Space {
	case "":
		return n.Local == "xmlns"
	case "xmlns":
		return true
	case "http://www.w3.org/2001/XMLSchema-instance":
		return n.Local == "schemaLocation" || n.Local == "noNamespaceSchemaLocation"
	default:
		return false
	}
}
