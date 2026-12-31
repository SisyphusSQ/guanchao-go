package quantsonar

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/index"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// IndexWeights 是 PRO 指数成分与权重产品。
const IndexWeights Product = "index_weight"

// IndexWeight 是 Day 当日来源所列的一条成分，保留指数和成分各自的场所代码。
// Weight 为百分数，缺失或无效为 nil。日期不能推作实际披露日或调样生效日。
type IndexWeight struct {
	IndexQuery
	Symbol, Zone            string
	Constituent             model.InstrumentID
	ConstituentSymbol, Name string
	Row                     int // 来源原始行号，从 1 开始。
	Weight                  *model.Value
}

// ErrUnverifiedIndexWeights 表示来源未声明完整性、权重分母及历史披露版本。
var ErrUnverifiedIndexWeights = errors.New("quantsonar: index coverage, denominator and publication unconfirmed")

var indexWeightEndpoint = guanchao.NewEndpoint[IndexQuery, IndexWeight]("index.reported_weights", IndexQuery.describe)

// IndexWeightEndpoint 查询指定日的原报成分和权重，不填充相邻日。
func IndexWeightEndpoint() *guanchao.Endpoint[IndexQuery, IndexWeight] {
	ep := *indexWeightEndpoint
	return &ep
}

type weightRow struct {
	Symbol   string
	Day      string `json:"trade_date"`
	Member   string `json:"con_symbol"`
	Name     string `json:"con_name"`
	Weight   json.RawMessage
	id       model.InstrumentID
	position int
}

func fetchIndexWeights(ctx context.Context, q IndexQuery, cursor string) (guanchao.Page[IndexWeight], error) {
	var page guanchao.Page[IndexWeight]
	if cursor != "" {
		return page, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
	}
	params, meta := q.parameters()
	counts := map[model.InstrumentID]int{}
	var position int
	raw, err := rows(ctx, "/v1/indices/index-weight", params, meta, 6000, func(b json.RawMessage) (weightRow, error) {
		position++
		var row weightRow
		if strictjson.DecodeExtensible(b, &row) != nil || row.Symbol != params.Get("symbol") || row.Day != params.Get("trade_date") {
			return row, model.ErrProtocol
		}
		id, e := stockID(row.Member)
		if e != nil {
			return row, model.ErrProtocol
		}
		row.id = id
		row.position = position
		counts[id]++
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
	for _, rec := range raw.Result.Records {
		if err := ctx.Err(); err != nil {
			return guanchao.Page[IndexWeight]{}, err
		}
		row := rec.Value
		issue := func(field string, kind model.ErrorKind, cause error) {
			out.Failures = append(out.Failures, model.Failure{Instrument: &q.ID, Object: "row." + strconv.Itoa(row.position) + "." + field, Coverage: meta.Coverage, Err: model.NewError(kind, cause)})
		}
		// 先核对身份。重复行即使只有一条含可读权重，也不择一。
		if counts[row.id] > 1 {
			issue("constituent", model.ErrData, guanchao.ErrKeyConflict)
			continue
		}
		v := IndexWeight{Row: row.position, IndexQuery: q, Symbol: row.Symbol, Zone: "Asia/Shanghai", Constituent: row.id, ConstituentSymbol: row.Member, Name: row.Name}
		n, e := number(row.Weight, model.UnitPercent, "")
		switch {
		case e != nil:
			issue("weight", model.ErrData, index.InvalidWeight)
		case n.Number == nil:
			issue("weight", model.ErrNotCovered, index.MissingWeight)
		default:
			v.Weight = &n
		}
		out.Records = append(out.Records, model.Record[IndexWeight]{Value: v})
	}
	out.Completeness = model.Failed
	if len(out.Records) > 0 {
		out.Completeness = model.Partial
		out.Failures = append(out.Failures, model.Failure{Instrument: &q.ID, Object: "coverage", Coverage: meta.Coverage, Err: model.NewError(model.ErrNotCovered, ErrUnverifiedIndexWeights)})
	}
	return page, nil
}
