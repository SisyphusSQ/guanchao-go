package quantsonar

import (
	"context"
	"encoding/json"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/index"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// IndexDaily 是需要账户的 FREE 指数日线产品。
const IndexDaily Product = "index_daily"

// IndexBar 是指定交易日的指数原报。价格、前收和涨跌以点计，涨跌幅按百分数保留。
// 成交量以手、成交额以千元计。来源未说明每手数量、币种或成交统计范围。
// 缺项留空，不能由其他字段推算。业务日不代表发布时刻。
type IndexBar struct {
	IndexQuery
	Symbol, Zone                    string
	Open, High, Low, Close          *model.Decimal
	Previous, Change, ChangePercent *model.Decimal
	VolumeLots, AmountThousands     *model.Decimal
}

var indexDailyEndpoint = guanchao.NewEndpoint[IndexQuery, IndexBar]("index.reported_bar", IndexQuery.describe)

// IndexDailyEndpoint 查询一个已核实的场所代码和交易日，不借用来源默认指数。
func IndexDailyEndpoint() *guanchao.Endpoint[IndexQuery, IndexBar] {
	ep := *indexDailyEndpoint
	return &ep
}

type indexDailyRow struct {
	Symbol                 string
	Day                    string `json:"trade_date"`
	Open, High, Low, Close json.RawMessage
	Previous               json.RawMessage `json:"pre_close"`
	Change                 json.RawMessage
	Percent                json.RawMessage `json:"pct_chg"`
	Vol, Amount            json.RawMessage
}

func fetchIndexDaily(ctx context.Context, q IndexQuery, cursor string) (guanchao.Page[IndexBar], error) {
	var page guanchao.Page[IndexBar]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	params, meta := q.parameters()
	raw, err := rows(ctx, "/v1/indices/daily", params, meta, 6000, func(b json.RawMessage) (indexDailyRow, error) {
		var row indexDailyRow
		if strictjson.DecodeExtensible(b, &row) != nil || row.Symbol != params.Get("symbol") || row.Day != params.Get("trade_date") {
			return row, model.ErrProtocol
		}
		return row, nil
	})
	if err != nil {
		return page, err
	}
	out := &page.Result
	out.Meta, out.Completeness, out.Failures = raw.Result.Meta, raw.Result.Completeness, raw.Result.Failures
	if len(raw.Result.Records) == 0 {
		return page, nil
	}
	fail := func(field string, kind model.ErrorKind, cause error) {
		out.Failures = append(out.Failures, model.Failure{Instrument: &q.ID, Object: field, Coverage: meta.Coverage, Err: model.NewError(kind, cause)})
	}
	if len(raw.Result.Records) > 1 {
		fail("day", model.ErrData, guanchao.ErrKeyConflict)
		out.Completeness = model.Failed
		return page, nil
	}
	row := raw.Result.Records[0].Value
	v := IndexBar{IndexQuery: q, Symbol: row.Symbol, Zone: "Asia/Shanghai"}
	const (
		signed      = -1
		nonNegative = 0
		positive    = 1
	)
	read := func(name string, b json.RawMessage, minSign int) *model.Decimal {
		n, err := number(b, "", "")
		switch {
		case err != nil:
			fail(name, model.ErrData, err)
		case n.Number == nil:
			fail(name, model.ErrNotCovered, index.ErrMissingField)
		case n.Number.Sign() < minSign:
			fail(name, model.ErrData, nil)
		default:
			return n.Number
		}
		return nil
	}
	v.Open, v.High = read("open", row.Open, positive), read("high", row.High, positive)
	v.Low, v.Close = read("low", row.Low, positive), read("close", row.Close, positive)
	v.Previous, v.Change = read("pre_close", row.Previous, positive), read("change", row.Change, signed)
	v.ChangePercent = read("pct_chg", row.Percent, signed)
	v.VolumeLots, v.AmountThousands = read("vol", row.Vol, nonNegative), read("amount", row.Amount, nonNegative)
	for _, p := range []*model.Decimal{v.Open, v.High, v.Low, v.Close} {
		if p != nil && (v.Low != nil && p.Cmp(*v.Low) < 0 || v.High != nil && p.Cmp(*v.High) > 0) {
			v.Open, v.High, v.Low, v.Close = nil, nil, nil, nil
			fail("points", model.ErrData, nil)
			break
		}
	}
	if v.VolumeLots != nil || v.AmountThousands != nil {
		fail("turnover", model.ErrNotCovered, index.ErrUnverifiedTurnover)
	}
	if v.Open == nil && v.High == nil && v.Low == nil && v.Close == nil && v.Previous == nil &&
		v.Change == nil && v.ChangePercent == nil && v.VolumeLots == nil && v.AmountThousands == nil {
		out.Completeness = model.Failed
		return page, nil
	}
	out.Records = append(out.Records, model.Record[IndexBar]{Value: v})
	if len(out.Failures) != 0 {
		out.Completeness = model.Partial
	}
	return page, nil
}
