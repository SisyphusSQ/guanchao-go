package security

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/calendar"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// Membership 区分有依据的纳入、排除以及缺少依据。
type Membership string

const (
	Included     Membership = "included"
	Excluded     Membership = "excluded"
	Undetermined Membership = "undetermined"
)

// Decision 保留判断和主要依据。Reason 取状态值或缺口、筛选条件标识。
type Decision struct {
	Status Membership
	Reason string
}

// Member 是指定场所的一只股票的两项独立判断。缺少当日身份时 Instrument 为空。
type Member struct {
	Scope      Scope
	ID         ID
	Day        model.Date
	Instrument *model.InstrumentID `json:",omitempty"`
	ShortName  string
	Board      string
	Listing    Listing
	Risk       Risk
	Market     calendar.Status
	Trading    TradingStatus
	Listed     Decision
	Tradable   Decision
}

// UniverseQuery 以交易日和信息截止点回放历史股票池。Venue 留空查询名录中该市场的全部预期股票范围。
// At 非零时按该交易日的场内时刻判断。额外筛选项只作用于 Tradable。
type UniverseQuery struct {
	Market                 model.Market
	Venue                  model.Venue
	Day                    model.Date
	AsOf                   time.Time
	At                     time.Time
	Boards                 []string
	ExcludeWarnings        bool
	ExcludeDelistingPeriod bool
}

// Universe 组合历史名录、场所日历、上市阶段和个股停复牌证据。
type Universe struct {
	source    string
	directory *Directory
	venues    map[Scope]*Halts
}

// NewUniverse 为每个场所绑定一份状态资料，预期场所由名录声明，缺少的部分在查询时报告。
func NewUniverse(source string, directory *Directory, venues ...*Halts) (*Universe, error) {
	if directory == nil || !slices.ContainsFunc(directory.scopes, func(s Scope) bool { return s.Asset == model.AssetStock }) {
		return nil, model.ErrInvalidRequest
	}
	u := &Universe{source: source, directory: directory, venues: make(map[Scope]*Halts)}
	if err := u.meta(model.Coverage{Market: directory.scopes[0].Market}).Validate(); err != nil {
		return nil, model.NewError(model.ErrInvalidRequest, err)
	}
	for _, h := range venues {
		if h == nil || h.cal == nil {
			return nil, model.ErrInvalidRequest
		}
		info := h.cal.Info()
		s := Scope{Market: info.Market, Venue: info.Venue, Asset: model.AssetStock}
		if u.venues[s] != nil || !slices.Contains(directory.scopes, s) {
			return nil, model.ErrInvalidRequest
		}
		u.venues[s] = h
	}
	return u, nil
}

func (u *Universe) meta(c model.Coverage) model.Provenance {
	return model.Provenance{Source: u.source, Method: model.MethodCompute, Precision: model.PrecisionDate, Origin: model.OriginDerived, Coverage: c}
}

// Lookup 逐证券返回纳入、排除或未知。部分缺失时须同时处理 Records 和 Failures。
func (u *Universe) Lookup(ctx context.Context, q UniverseQuery) (model.Result[Member], error) {
	if _, err := q.describe(); err != nil {
		return model.Result[Member]{}, err
	}
	r, err := u.lookup(ctx, q)
	if err != nil {
		return r, err
	}
	return r, r.Err()
}

func (u *Universe) lookup(ctx context.Context, q UniverseQuery) (model.Result[Member], error) {
	coverage := model.Coverage{Market: q.Market, Dates: &model.DateRange{Start: q.Day, End: q.Day}}
	out := model.Result[Member]{Meta: u.meta(coverage), Completeness: model.Complete}
	requested, available, onlyMissing := false, false, true
	for _, s := range u.directory.scopes {
		if s.Market != q.Market || s.Asset != model.AssetStock || q.Venue != "" && q.Venue != s.Venue {
			continue
		}
		if err := ctx.Err(); err != nil {
			return model.Result[Member]{}, err
		}
		requested = true
		batch, issue := u.directory.selectSnapshot(s, q.Day, q.AsOf)
		if batch == nil || !batch.Complete || u.venues[s] == nil {
			if issue == nil {
				issue = model.NewError(model.ErrNotCovered, nil)
			} else {
				onlyMissing = false
			}
			out.Failures = append(out.Failures, model.Failure{Object: s.label(), Coverage: coverage, Err: issue})
		}
		available = available || batch != nil
		rows := make(map[ID]*Entry)
		if batch != nil {
			for i := range batch.Entries {
				e := &batch.Entries[i]
				if e.Dates.Contains(q.Day) {
					rows[e.ID] = e
				}
			}
		}
		h := u.venues[s]
		if h != nil {
			// 当前名录可能已经移除该证券。仅在当时已有上市阶段依据时补入稳定键，不暴露未来身份。
			for _, id := range slices.Sorted(maps.Keys(h.history.data[s])) {
				evidence := h.history.data[s][id]
				if rows[id] != nil {
					continue
				}
				if _, err := evidence.listings.at(q.Day, q.AsOf); err == nil {
					rows[id] = nil
				} else if !errors.Is(err, model.ErrNotCovered) {
					onlyMissing = false
					out.Failures = append(out.Failures, stockFailure(s.label(), coverage, err))
				}
			}
		}
		for _, id := range slices.Sorted(maps.Keys(rows)) {
			entry := rows[id]
			if err := ctx.Err(); err != nil {
				return model.Result[Member]{}, err
			}
			member, field, err := q.member(s, id, entry, h)
			out.Records = append(out.Records, model.Record[Member]{Value: member})
			if err != nil {
				failure := stockFailure(field, coverage, err)
				failure.Instrument = member.Instrument
				out.Failures = append(out.Failures, failure)
			}
		}
	}
	if !requested {
		return model.Result[Member]{}, model.ErrUnsupported
	}
	if len(out.Failures) != 0 {
		out.Completeness = model.Partial
		if !available && len(out.Records) == 0 {
			out.Completeness = model.Failed
			if onlyMissing {
				out.Completeness = model.NotCovered
				out.Failures = nil
			}
		}
	}
	return out, nil
}

func (q UniverseQuery) member(s Scope, id ID, entry *Entry, h *Halts) (Member, string, error) {
	m := Member{Scope: s, ID: id, Day: q.Day, Trading: TradingUnknown, Listed: Decision{Undetermined, "listing"}, Tradable: Decision{Undetermined, "venue"}}
	if entry != nil {
		instrument := entry.Instrument
		m.Instrument = &instrument
		m.ShortName, m.Board = entry.ShortName, entry.Board
	}
	if h == nil {
		return m, "", nil
	}

	day := HaltDay{Scope: s, ID: id, Day: q.Day, Status: TradingUnknown}
	stage, err := h.evaluate(&day, HaltQuery{Scope: s, ID: id, AsOf: q.AsOf, At: q.At})
	m.Market, m.Trading, m.Listing = day.Market, day.Status, day.Listing
	rows := h.history.data[s][id]
	var riskErr, listingErr, nameErr error
	if rows != nil {
		// 休市或场次未知时，上市范围仍可按独立证据确定。
		if m.Listing == "" && stage != "listing" {
			phase, e := rows.listings.at(q.Day, q.AsOf)
			listingErr = e
			if phase != nil {
				m.Listing = phase.Value
			}
		}
		if name, e := rows.shortNames.at(q.Day, q.AsOf); e == nil {
			m.ShortName = name.Value
		} else if !errors.Is(e, model.ErrNotCovered) {
			m.ShortName = ""
			nameErr = e
		}
		risk, e := rows.risks.at(q.Day, q.AsOf)
		riskErr = e
		if risk != nil {
			m.Risk = risk.Value
		}
	}
	switch m.Listing {
	case "":
	case BeforeListing, Delisted:
		m.Listed = Decision{Excluded, string(m.Listing)}
	default:
		m.Listed = Decision{Included, string(m.Listing)}
	}
	m.Tradable = q.tradeDecision(m, stage, err)
	if err != nil {
		return m, stage, err
	}
	if listingErr != nil {
		return m, "listing", listingErr
	}
	if m.Listed.Status == Undetermined {
		return m, "listing", model.ErrNotCovered
	}
	if entry == nil && m.Listed.Status == Included {
		return m, "directory", model.ErrNotCovered
	}
	if m.Tradable.Reason == "risk" && riskErr != nil {
		return m, "risk", riskErr
	}
	if m.Tradable.Status == Undetermined {
		return m, m.Tradable.Reason, model.ErrNotCovered
	}
	if nameErr != nil {
		return m, "short_name", nameErr
	}
	if riskErr != nil && !errors.Is(riskErr, model.ErrNotCovered) {
		return m, "risk", riskErr
	}
	return m, "", nil
}

// 已有独立依据可排除时仍在批次保留缺失项。缺少必要依据时不得默认纳入。
func (q UniverseQuery) tradeDecision(m Member, stage string, err error) Decision {
	switch {
	case m.Listed.Status == Excluded || m.Listing == ListingSuspended || m.Listing == TradingEnded:
		return Decision{Excluded, string(m.Listing)}
	case m.Trading == MarketClosed || m.Trading == OutsideSession || m.Trading == Halted:
		return Decision{Excluded, string(m.Trading)}
	case q.ExcludeDelistingPeriod && m.Listing == DelistingPeriod:
		return Decision{Excluded, "filter.delisting"}
	case q.ExcludeWarnings && m.Risk != "" && m.Risk != NoWarning:
		return Decision{Excluded, "filter.warning"}
	case len(q.Boards) > 0 && m.Board != "" && !slices.Contains(q.Boards, m.Board):
		return Decision{Excluded, "filter.board"}
	case m.Instrument == nil:
		return Decision{Undetermined, "directory"}
	case err != nil:
		return Decision{Undetermined, stage}
	case q.ExcludeWarnings && m.Risk == "":
		return Decision{Undetermined, "risk"}
	case len(q.Boards) > 0 && m.Board == "":
		return Decision{Undetermined, "board"}
	case m.Trading == IntradayHalt:
		return Decision{Undetermined, string(m.Trading)}
	case m.Trading == NoHalt || m.Trading == Resumed:
		return Decision{Included, string(m.Trading)}
	default:
		return Decision{Undetermined, "halt"}
	}
}
