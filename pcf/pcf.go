// Package pcf 读取用户有权使用的沪深 ETF 申购赎回清单。
// Read 和文件适配器离线运行。只有显式选择在线端点才会下载单份公告。
// 它按文件还原单个篮子的披露值，不发送申赎委托，不判断当日是否可交易。
package pcf

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

// Format 绑定市场和字段定义。两个市场的 XML 不能互换。
type Format string

const (
	SSE21            Format = "sse-2.1"            // 上交所 IS118 2.4，公告文件 2.1 版。
	SSEXML           Format = "sse-xml"            // 同一规范的 XML 公告文件。
	SSEDefinitionXML Format = "sse-definition-xml" // 同一规范表 5，管理人提供的 XML 定义文件。
	SZSE10           Format = "szse-1.0"           // 深交所基金公司接口 1.31，PCF 内部版本 1.0。
	EFunds100        Format = "efunds-etf100"      // 易方达深证 100 历史档案，[ETF100] 八列文本，Version 为字面量 null。
)

func (f Format) shanghaiXML() bool {
	return f == SSEXML || f == SSEDefinitionXML
}

// Query 要求独立指定预期日及二级市场 ETF 标识。可由 fund.Candidate.Instrument 取得 ETF。
// 每次查询消费一个文件，Input 的关闭及重读由调用方负责。
type Query struct {
	ETF      model.InstrumentID
	Day      model.Date
	Format   Format
	Input    io.Reader
	Encoding table.Encoding // 文本支持 UTF-8、GBK 或 GB18030。SSE21 默认 UTF-8，EFunds100 默认 GBK。
	SZRoot   string         // 深市按同版 schema 或发布方另一份已核实的清单指定根元素本地名。
}

func (q Query) validate() error {
	if q.Input == nil {
		return model.ErrInvalidRequest
	}
	return q.validateFormat()
}

func (q Query) validateFormat() error {
	if q.Day.Validate() != nil || q.ETF.Validate() != nil ||
		q.ETF.Market != model.MarketCN || q.ETF.Asset != model.AssetETF {
		return model.ErrInvalidRequest
	}
	if q.Format != SSE21 && q.Format != EFunds100 && q.Encoding != "" || q.Format != SZSE10 && q.SZRoot != "" {
		return model.ErrInvalidRequest
	}
	switch q.Encoding {
	case "", table.UTF8, table.GBK, table.GB18030:
	default:
		return model.ErrUnsupported
	}
	switch q.Format {
	case SSE21, SSEXML, SSEDefinitionXML:
		if q.ETF.Venue != model.VenueXSHG {
			return model.ErrInvalidRequest
		}
	case EFunds100:
		if q.ETF.Venue != model.VenueXSHE || q.ETF.Code != "159901" {
			return model.ErrInvalidRequest
		}
	case SZSE10:
		if strings.TrimSpace(q.SZRoot) == "" || q.ETF.Venue != model.VenueXSHE {
			return model.ErrInvalidRequest
		}
	default:
		return model.ErrUnsupported
	}
	return nil
}

// Basket 对应一个业务日的一个申赎单位。Header 保留业务字段名到原文本的映射。
// 管理人定义文件不返回申赎账户和交易单元，Header["Version"] 是当日传递序号。
type Basket struct {
	ETF                    model.InstrumentID
	Day                    model.Date
	Format                 Format
	XMLRoot                string
	Header                 map[string]string
	CreationRedemptionUnit model.Value // 基金份额
	EstimatedCash          model.Value // Day 预估现金差额，元
	MaxCashRatio           model.Value // 比率，1 表示整体
	Previous               Valuation
	Mechanism              string // 沪市 XML 的 CreationRedemptionMechanism 原码
	DeclaredCount          int
	ShenzhenCount          *int // 仅深市另报深市成分数，含虚拟券
	Components             []Component
}

// Valuation 单独保存清单指定的估值日及人民币金额，日期不按自然日倒推。
type Valuation struct {
	Day      model.Date
	NAVperCU model.Value // 每申赎单位净值
	NAV      model.Value // 每基金份额净值
	Cash     model.Value // 每申赎单位现金差额
}

// Rule 表示原清单的替代规则。深市还须查看 Physical，揭示行不能充当实物对价。
type Rule string

const (
	Forbidden Rule = "forbidden" // 禁止现金替代
	Allowed   Rule = "allowed"   // 可以现金替代，不表示赎回时也可自由替代
	Required  Rule = "required"  // 必须现金替代
	Refund    Rule = "refund"    // 退补现金替代，按管理人后续结果退补
)

// Component 是清单中的一行，不假定标的一定为股票。
// 数量沿用原标的的计量口径（股票为股等），nil 表示未提供。各金额均为元。
type Component struct {
	Line                         int
	Fields                       map[string]string
	Code, Name, MarketID         string
	Venue                        model.Venue // 仅映射可识别的交易所，空值不从代码推断
	Quantity                     *model.Decimal
	Flag                         string
	Rule                         Rule
	Physical                     *bool // 深市有效实物对价标识，含规范默认值
	Virtual                      bool  // 深市虚拟券 159900
	Premium, Discount            model.Value
	Cash                         model.Value // 沪市单一替代金额
	CreationCash, RedemptionCash model.Value // 深市分别披露
}

// Error 定位文件错误。行号和成分序号从 1 开始，0 表示无对应位置。
// Field 使用已知字段别名或固定的结构标签。诊断字符串不包含扩展标签名或字段值。
type Error struct {
	Kind            model.ErrorKind
	Line, Component int
	Field, Problem  string
	flag            string
}

func (e Error) Error() string {
	return fmt.Sprintf("pcf: line %d, component %d, %s: %s", e.Line, e.Component, e.Field, e.Problem)
}

func (e Error) GoString() string { return e.Error() }

func (e Error) Unwrap() error { return e.Kind }

// UnknownFlag 供本地排查未知替代标记，可能含未经清洗的输入，勿直接写入日志。
func (e *Error) UnknownFlag() string { return e.flag }

// Read 原子读取一份清单，任何一行失败都不返回可用篮子。
func Read(ctx context.Context, q Query) (Basket, error) {
	if err := q.validate(); err != nil {
		return Basket{}, err
	}
	return read(ctx, q)
}

const maxBytes = 16 << 20

func read(ctx context.Context, q Query) (Basket, error) {
	if err := ctx.Err(); err != nil {
		return Basket{}, err
	}
	raw, err := readBytes(q.Input)
	if err != nil {
		return Basket{}, err
	}
	return parse(ctx, q, raw)
}

func readBytes(input io.Reader) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(input, maxBytes+1))
	if err != nil {
		return nil, model.NewError(model.ErrParse, err)
	}
	if len(raw) > maxBytes {
		return nil, &Error{Kind: model.ErrParse, Field: "file", Problem: "文件超过 16 MiB"}
	}
	return raw, nil
}

// 文件和单份网络响应在各自的读入边界限制大小，共用同一套结构和业务校验。
func parse(ctx context.Context, q Query, raw []byte) (Basket, error) {
	if err := ctx.Err(); err != nil {
		return Basket{}, err
	}

	doc := document{header: newRow(1, 0)}
	var err error
	if q.Format == SSE21 || q.Format == EFunds100 {
		err = doc.text(ctx, raw, q.Format, q.Encoding)
	} else {
		err = doc.xml(ctx, raw, q)
	}
	if err != nil {
		return Basket{}, err
	}
	return doc.basket(ctx, q)
}

type document struct {
	root   string
	header row
	rows   []row
}

type row struct {
	line, index int
	fields      map[string]string
	lines       map[string]int
}

func newRow(line, index int) row {
	return row{line: line, index: index, fields: map[string]string{}, lines: map[string]int{}}
}

func (r row) put(name, value string, line int) error {
	if _, ok := r.fields[name]; ok {
		return syntax(line, r.index, "field", "重复字段")
	}
	r.fields[name], r.lines[name] = value, line
	return nil
}

func (r row) get(name string) string { return strings.TrimSpace(r.fields[name]) }

func (r row) invalid(field, problem string) *Error {
	line := r.lines[field]
	if line == 0 {
		line = r.line
	}
	return &Error{Kind: model.ErrData, Line: line, Component: r.index, Field: field, Problem: problem}
}

func syntax(line, index int, field, problem string) *Error {
	return &Error{Kind: model.ErrParse, Line: line, Component: index, Field: field, Problem: problem}
}
