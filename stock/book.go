package stock

import (
	"context"
	"errors"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// BookRequest 按报价时刻读取盘中快照。Depth 是所需最少档数，范围 1 至 5。
// Expected 可选，仅当来源保证在所选范围内序号连续时填写。
type BookRequest struct {
	EventWindow
	Depth    int
	Expected *SequenceRange
}

func (q BookRequest) scope() (guanchao.Scope, error) {
	if q.Depth < 1 || q.Depth > 5 || !validExpected(q.Expected) {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return q.EventWindow.scope("snapshot")
}

// LevelInput 的 Rank 从最优档 1 开始。明确无挂单时仅填 Rank 和 Empty。
// 来源未报告的档位直接省略，不能补零。
type LevelInput struct {
	Rank            int
	Empty           bool
	Price, Quantity *model.Value
}

// BookInput 是来源的一次盘口观察。Depth 是实际披露深度，最多五档。
type BookInput struct {
	Event
	Depth      int
	Bids, Asks []LevelInput
	Lot        *model.QuantitySpec
}

// LevelState 区分有效挂单、明示空档、缺报和来源深度之外。
type LevelState string

const (
	LevelQuoted      LevelState = "quoted"
	LevelEmpty       LevelState = "empty"
	LevelMissing     LevelState = "missing"
	LevelUnavailable LevelState = "unavailable"
)

// Level 只有在 State 为 LevelQuoted 时含有效的价格和挂单股数。
type Level struct {
	Rank            int
	State           LevelState
	Price, Quantity *model.Conversion
}

// BookSide 按原始档号排列，Levels[0] 对应最优档。Available 只计有价量的档。
type BookSide struct {
	Levels    [5]Level
	Available int
}

// Book 保留一次报价时刻的买卖盘，不代表两次快照之间的变化。
type Book struct {
	Event
	Depth      int
	Bids, Asks BookSide
}

// ErrBookDepth 表示来源深度不足或所需档位没有报告。
var ErrBookDepth = errors.New("insufficient order book depth")

var bookEndpoint = guanchao.NewEndpoint[BookRequest, BookInput]("stock.book", BookRequest.scope)

// BookEndpoint 返回盘口快照的原始取页端点。
func BookEndpoint() *guanchao.Endpoint[BookRequest, BookInput] {
	ep := *bookEndpoint
	return &ep
}

// QueryBook 读取并按来源序号整理盘口。缺档时保留其他可用档位，并返回部分错误。
func QueryBook(ctx context.Context, c *guanchao.Client, sel guanchao.Selection, q BookRequest) (EventResult[Book], error) {
	raw, total, err := guanchao.QueryWithTotal(ctx, c, BookEndpoint(), sel, q)
	return checkEvents(q.EventWindow, q.Expected, raw, total, err, func(v BookInput) Event { return v.Event }, q.normalize)
}

func (q BookRequest) normalize(in BookInput) (Book, []model.Failure, error) {
	if in.Depth < 1 || in.Depth > 5 {
		return Book{}, nil, model.ErrInvalidValue
	}
	v := Book{Event: in.Event, Depth: in.Depth}
	var issues []model.Failure
	var currency model.Currency
	for _, side := range []struct {
		name   string
		levels []LevelInput
		dest   *BookSide
	}{{"bid", in.Bids, &v.Bids}, {"ask", in.Asks, &v.Asks}} {
		fail := func(rank int, cause error) {
			e := &EventError{Sequence: in.Sequence, Field: "level", Side: side.name, Rank: rank, cause: cause}
			issues = append(issues, eventFailure(q.EventWindow, in.Sequence, e.Field, e))
		}
		var seen [5]bool
		for i := range side.dest.Levels {
			state := LevelMissing
			if i >= in.Depth {
				state = LevelUnavailable
			}
			side.dest.Levels[i] = Level{Rank: i + 1, State: state}
		}
		for _, raw := range side.levels {
			if raw.Rank < 1 || raw.Rank > in.Depth {
				fail(raw.Rank, model.ErrProtocol)
				continue
			}
			i := raw.Rank - 1
			slot := &side.dest.Levels[i]
			if seen[i] {
				*slot = Level{Rank: raw.Rank, State: LevelMissing}
				fail(raw.Rank, guanchao.ErrKeyConflict)
				continue
			}
			seen[i] = true
			if raw.Empty && raw.Price == nil && raw.Quantity == nil {
				slot.State = LevelEmpty
				continue
			}
			if raw.Empty || raw.Price == nil || raw.Quantity == nil {
				fail(raw.Rank, model.ErrInvalidValue)
				continue
			}
			p, n, err := priceAndShares(*raw.Price, *raw.Quantity, in.Lot)
			if err != nil {
				fail(raw.Rank, err)
				continue
			}
			if currency != "" && currency != p.Normalized.Currency {
				fail(raw.Rank, model.ErrInvalidCurrency)
				continue
			}
			currency = p.Normalized.Currency
			slot.State, slot.Price, slot.Quantity = LevelQuoted, &p, &n
		}
		var prev *model.Decimal
		for i, l := range side.dest.Levels {
			if i < q.Depth && !seen[i] {
				fail(l.Rank, errors.Join(model.ErrNotCovered, ErrBookDepth))
			}
			if l.State != LevelQuoted {
				continue
			}
			p := l.Price.Normalized.Number
			if prev != nil && (side.name == "bid" && p.Cmp(*prev) >= 0 || side.name == "ask" && p.Cmp(*prev) <= 0) {
				fail(l.Rank, model.ErrInvalidValue)
				side.dest.Levels[i] = Level{Rank: l.Rank, State: LevelMissing}
				continue
			}
			side.dest.Available++
			prev = p
		}
	}
	return v, issues, nil
}
