package bond

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// Underlying 以同一名录的稳定证券标识关联正股，实际代码按业务日重新解析。
type Underlying struct {
	Market model.Market
	Venue  model.Venue
	ID     security.ID
}

// Convertible 是本次发行在所覆盖历史起点的转股约定。更正使用相同起点及新的披露版本。
// IssueSize 为发行总额，InitialPrice 为覆盖起点每股价格，两者使用关联条款的货币主单位。
// Window 是合同转股起止日期闭区间，缺失时不能确认期间。
type Convertible struct {
	Key
	Edition
	Issued       model.Date
	IssueSize    *model.Decimal
	Stock        *Underlying
	Window       *model.DateRange
	InitialPrice *model.Decimal
	Notes        string
}

func (c Convertible) clone() Convertible {
	c.Edition = c.Edition.clone()
	c.Stock = clone(c.Stock)
	c.Window = clone(c.Window)
	c.IssueSize = clone(c.IssueSize)
	c.InitialPrice = clone(c.InitialPrice)
	return c
}

func (c Convertible) validate() error {
	if err := c.Key.Validate(); err != nil {
		return err
	}
	if err := c.Edition.validate(); err != nil {
		return err
	}
	if c.Issued.Validate() != nil || c.Window != nil && (c.Window.Validate() != nil || c.Window.Start < c.Issued) {
		return model.ErrInvalidTime
	}
	if c.IssueSize != nil && c.IssueSize.Sign() <= 0 || c.InitialPrice != nil && c.InitialPrice.Sign() < 0 {
		return model.ErrInvalidValue
	}
	if s := c.Stock; s != nil && (model.ValidateMarketVenue(s.Market, s.Venue) != nil || strings.TrimSpace(string(s.ID)) == "") {
		return model.ErrInvalidInstrumentID
	}
	return nil
}

// EventKind 是公告涉及的单项条款。一份公告可给出多项独立事件。
type EventKind string

const (
	AdjustPrice     EventKind = "adjust_price"
	ResetPrice      EventKind = "reset_price"
	Call            EventKind = "call"
	Put             EventKind = "put"
	RatingChange    EventKind = "rating"
	ConversionPause EventKind = "conversion_pause"
	TradingPause    EventKind = "trading_pause"
	ConversionEnd   EventKind = "conversion_end"
)

// Stage 只表达该文件已披露的决定或结果，不按日期自动从触发升级为实施。
type Stage string

const (
	Proposed    Stage = "proposed"
	Triggered   Stage = "triggered"
	Confirmed   Stage = "confirmed"
	Implemented Stage = "implemented"
	Withdrawn   Stage = "withdrawn"
)

// ExerciseResult 保留发行人公布的实际赎回或回售数量（张）和总金额（条款币种主单位）。
// Payable 为公告安排的付款日，实际入账应另据债券 Payment 记录。
type ExerciseResult struct {
	Count   *int64
	Total   *model.Decimal
	Payable model.Date `json:",omitempty"`
}

// TermEvent 表示一次披露。Case 在同一只券的一次决策过程中保持不变。
// Previous 链接该过程的上一公告版本。未定生效日的提议、触发和整体撤销可不填 Effective。
// Through 是暂停或行使期的最后一天。Price 为每股转股价，或赎回/回售每张金额。
// 赎回和回售的计息、税费、登记、实际结果等口径保留在 Notes 与 Reference 中。
type TermEvent struct {
	Key
	Case              string
	Version           string
	Previous          string
	Kind              EventKind
	Stage             Stage
	Announced         model.Publication
	Effective         model.Date `json:",omitempty"`
	Through           model.Date `json:",omitempty"`
	Price             *model.Decimal
	PriorPriceVersion string
	Exercise          *ExerciseResult
	Agency            string
	Grade             string
	Reference         string
	Notes             string
}

func (e TermEvent) clone() TermEvent {
	e.Announced.At = clone(e.Announced.At)
	e.Price = clone(e.Price)
	if e.Exercise != nil {
		e.Exercise = clone(e.Exercise)
		e.Exercise.Count = clone(e.Exercise.Count)
		e.Exercise.Total = clone(e.Exercise.Total)
	}
	return e
}

func (e TermEvent) binding() bool { return e.Stage == Confirmed || e.Stage == Implemented }

func (e TermEvent) validate() error {
	if strings.TrimSpace(e.Case) == "" || strings.TrimSpace(e.Version) == "" || e.Previous == e.Version || strings.TrimSpace(e.Reference) == "" {
		return model.ErrData
	}
	if _, err := model.LatestPublished([]model.VersionTimes{{Published: e.Announced}}); err != nil {
		return err
	}
	switch e.Stage {
	case Proposed, Triggered, Confirmed, Implemented, Withdrawn:
	default:
		return model.ErrData
	}
	if !validDates(e.Effective, e.Through) || reversed(e.Effective, e.Through) || e.binding() && e.Effective == "" {
		return model.ErrInvalidTime
	}
	if e.Price != nil && e.Price.Sign() < 0 {
		return model.ErrInvalidValue
	}
	if x := e.Exercise; x != nil {
		if (e.Kind != Call && e.Kind != Put) || e.Stage != Implemented || !validDates(x.Payable) || x.Count != nil && *x.Count < 0 || x.Total != nil && x.Total.Sign() < 0 {
			return model.ErrData
		}
	}
	switch e.Kind {
	case AdjustPrice, ResetPrice:
		if e.Through != "" {
			return model.ErrInvalidTime
		}
	case Call, Put, ConversionPause, TradingPause, ConversionEnd:
	case RatingChange:
		if strings.TrimSpace(e.Agency) == "" || e.binding() && strings.TrimSpace(e.Grade) == "" {
			return model.ErrData
		}
	default:
		return model.ErrData
	}
	return nil
}

// Convertibles 共享自有债券条款和证券名录，不内置外部公告库。
type Convertibles struct {
	book      *Book
	directory *security.Directory
	contracts map[Key][]Convertible
	events    map[Key][]TermEvent
}

// NewConvertibles 复制合同和公告。目录缺失可供检索条款，但查询会明确报告正股映射缺口。
func NewConvertibles(book *Book, directory *security.Directory, contracts []Convertible, events []TermEvent) (*Convertibles, error) {
	if book == nil || len(contracts) == 0 {
		return nil, model.ErrInvalidRequest
	}
	c := &Convertibles{book: book, directory: directory, contracts: make(map[Key][]Convertible), events: make(map[Key][]TermEvent)}
	for i, row := range contracts {
		if err := row.validate(); err != nil {
			return nil, fmt.Errorf("convertible %d: %w", i, model.NewError(model.ErrData, err))
		}
		if len(book.versions[row.Key]) == 0 {
			return nil, model.ErrNotCovered
		}
		group := c.contracts[row.Key]
		if slices.ContainsFunc(group, func(prev Convertible) bool { return prev.Effective != row.Effective || prev.Version == row.Version }) {
			return nil, model.NewError(model.ErrData, model.ErrVersionConflict)
		}
		c.contracts[row.Key] = append(group, row.clone())
	}
	for i, e := range events {
		if len(c.contracts[e.Key]) == 0 {
			return nil, model.ErrNotCovered
		}
		if err := e.validate(); err != nil {
			return nil, fmt.Errorf("event %d: %w", i, model.NewError(model.ErrData, err))
		}
		c.events[e.Key] = append(c.events[e.Key], e.clone())
	}
	return c, nil
}

// ConversionState 给出合同和公告层面的转股阶段，不评价交易可执行性。
type ConversionState string

const (
	ConversionUnknown ConversionState = "unknown"
	NotStarted        ConversionState = "not_started"
	InWindow          ConversionState = "in_window"
	Paused            ConversionState = "paused"
	Ended             ConversionState = "ended"
)

// ConversionQuery 以发行身份、合同日期和信息截止时刻查询一只转债。
type ConversionQuery struct {
	Key
	Date model.Date
	AsOf time.Time
}

func (q ConversionQuery) valid() bool {
	return q.Key.Validate() == nil && q.Date.Validate() == nil && !q.AsOf.IsZero()
}

// Conversion 保留条款、对应正股、全部可见公告和每个过程当前有约束力的安排。
// Calendar 包含已确认但未到生效日的安排，不能直接当作已实施。Ratings 按机构分别选择。
type Conversion struct {
	Bond          Snapshot
	Contract      Convertible
	Stock         *security.Candidate
	Announcements []TermEvent
	Calendar      []TermEvent
	Ratings       []TermEvent
	Price         *model.Decimal
	PriceVersion  string
	State         ConversionState
	TradingPaused bool
}

var (
	// ErrUnderlying 表示缺少明确、唯一且当时可知的正股映射。
	ErrUnderlying = errors.New("missing convertible underlying")
	// ErrConversionPrice 表示未取得正数转股价，不能用旧价格或零值补齐。
	ErrConversionPrice = errors.New("unavailable conversion price")
	// ErrWindow 表示没有足够信息判定合同转股期。
	ErrWindow = errors.New("unknown conversion window")
)
