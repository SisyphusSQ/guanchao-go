package finance

import (
	"context"
	"errors"
	"math/big"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

var (
	// ErrUnusableClose 表示当日交易状态或成交证据不足以使用收盘价。
	ErrUnusableClose = errors.New("unconfirmed trading close")
	// ErrPriceDate 表示报价与交易日错位或错误地早于交易日公布。
	ErrPriceDate = errors.New("price date mismatch")
	// ErrMultipleClasses 表示单类报价不足以给公司全部股份定价。
	ErrMultipleClasses = errors.New("unpriced share classes")
	// ErrDividendHistory 表示所需现金分红窗口未核全或有冲突。
	ErrDividendHistory = errors.New("unconfirmed dividend history")
)

// ClosingPrice 绑定一条未复权原价和该版的可知时点。Trading 为当日状态，
// 由调用方按同一可知时点核实，Reference 可定位到日线和交易状态依据。
type ClosingPrice struct {
	ID        model.InstrumentID
	Date      model.Date
	Class     equity.ShareClass
	Close     model.Value
	Basis     stock.PriceBasis
	Status    stock.BarStatus
	Version   string
	Trading   security.TradingStatus
	Published model.Publication
	Reference string
}

// DividendCoverage 是调用方对同一证券现金分派资料完整性的确认。
// NoCash 仅在本次观察窗口确实没有现金分红时填写。区间两端均包含。
type DividendCoverage struct {
	ID        model.InstrumentID
	Class     equity.ShareClass
	Dates     model.DateRange
	Published model.Publication
	Reference string
	NoCash    bool
}

// PricingInputs 明确指定价格、股本口径、财报期间和分红资料。
// 财报相关项目按 Report 指定的合并范围计算，不猜测“最近一期”。
// 使用完整股本库时传 Capital 和 FloatScope。仅有当日总量时单独传 Totals。
type PricingInputs struct {
	Price      ClosingPrice
	Capital    *equity.CapitalBook
	Totals     *ClosingTotals `json:",omitempty"`
	FloatScope equity.FloatScope
	Statements *Book
	Report     ReportKey
	Actions    *equity.Book
	Cash       *DividendCoverage
}

// Estimate 是本地复算的一项结果。Amount 保留倍数分母的全部财务输入。
// 分母非正时只留证据和 Issue，无可用 Value。
type Estimate struct {
	Metric  ValuationMetric
	Formula string
	Value   *model.Value  `json:",omitempty"`
	Amount  *PeriodAmount `json:",omitempty"`
	Issue   string        `json:",omitempty"`
}

// Repricing 将各项共用的输入单列一次。Close 保留原始和归一化每股价格。
// 现金按各次除息时的每股含税金额记录，不调整历史股数。
type Repricing struct {
	ValuationKey
	AsOf         time.Time
	Class        equity.ShareClass      `json:",omitempty"`
	Close        *model.Conversion      `json:",omitempty"`
	PriceVersion string                 `json:",omitempty"`
	Published    *model.Publication     `json:",omitempty"`
	Reference    string                 `json:",omitempty"`
	Trading      security.TradingStatus `json:",omitempty"`
	Totals       *ClosingTotals         `json:",omitempty"`
	Shares       *equity.Shares         `json:",omitempty"`
	Cash         *DividendCoverage      `json:",omitempty"`
	Window       *model.DateRange       `json:",omitempty"`
	Events       []equity.Event         `json:",omitempty"`
	Result       model.Result[Estimate]
}

func publishedBy(p model.Publication, at time.Time) error {
	visible, err := p.VisibleAt(at)
	if err != nil {
		return err
	}
	if !visible {
		return model.ErrNotCovered
	}
	return nil
}

func clonePublication(p model.Publication) model.Publication {
	if p.At != nil {
		at := *p.At
		p.At = &at
	}
	return p
}

// 用上海日界判断交易日以前的披露。日期级时区若跨越日界，则不能证明先后。
func announcedFor(day model.Date, p model.Publication) error {
	zone, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return err
	}
	start, err := time.ParseInLocation(time.DateOnly, string(day), zone)
	if err != nil {
		return err
	}
	earlier, err := p.VisibleAt(start.Add(-time.Nanosecond))
	if err != nil {
		return err
	}
	if earlier {
		return ErrPriceDate
	}
	return nil
}

func (r *Repricing) price(p ClosingPrice) error {
	if err := publishedBy(p.Published, r.AsOf); err != nil {
		return err
	}
	if p.ID != r.ID {
		return model.ErrInvalidInstrumentID
	}
	if p.Date != r.Date {
		return ErrPriceDate
	}
	if err := announcedFor(r.Date, p.Published); err != nil {
		return err
	}
	if p.Class != equity.AShare && p.Class != equity.BShare {
		return model.ErrInvalidRequest
	}
	if p.Basis != stock.Unadjusted {
		return stock.ErrPriceBasis
	}
	if strings.TrimSpace(p.Reference) == "" || p.Status != stock.Final {
		return ErrUnusableClose
	}
	switch p.Trading {
	case security.NoHalt, security.Resumed, security.IntradayHalt:
	default:
		return ErrUnusableClose
	}
	close, err := p.Close.Convert(model.UnitCurrency, nil)
	if err != nil {
		return err
	}
	if close.Normalized.Number == nil || close.Normalized.Number.Sign() <= 0 {
		return ErrUnusableClose
	}
	if close.Normalized.Currency != r.Currency {
		return model.ErrInvalidCurrency
	}
	r.Close = &close
	r.Class = p.Class
	r.PriceVersion = p.Version
	pub := clonePublication(p.Published)
	r.Published = &pub
	r.Reference = p.Reference
	r.Trading = p.Trading
	return nil
}

// Reprice 按项目返回精确市值和保留八位小数、半偶舍入的比率。
// 证券或定稿收盘价无法对齐时拒绝整次用价，其他缺口只影响依赖它的项目。
func Reprice(ctx context.Context, q ValuationQuery, in PricingInputs) (Repricing, error) {
	if err := ctx.Err(); err != nil {
		return Repricing{}, err
	}
	if _, err := q.describe(); err != nil {
		return Repricing{}, model.NewError(model.ErrInvalidRequest, err)
	}
	r := Repricing{ValuationKey: q.ValuationKey, AsOf: q.AsOf}
	r.Result.Meta = q.provenance("guanchao")
	r.Result.Meta.Method, r.Result.Meta.Origin = model.MethodCompute, model.OriginDerived
	if err := r.price(in.Price); err != nil {
		r.Result.Completeness = model.Failed
		r.Result.Failures = []model.Failure{q.failure("close", err)}
		return r, r.Result.Err()
	}
	var shares *shareBasis
	var sharesErr error
	for _, m := range q.Metrics {
		if err := ctx.Err(); err != nil {
			return Repricing{}, err
		}
		if m != DividendYield && shares == nil && sharesErr == nil {
			shares, sharesErr = r.loadShares(ctx, in)
		}
		e := Estimate{Metric: m}
		var err error
		switch {
		case m == DividendYield:
			e.Formula = "sum(gross_cash_per_share_ex_12m) / close"
			e.Value, err = r.yield(ctx, in)
		case sharesErr != nil:
			err = sharesErr
		default:
			err = r.estimate(ctx, in, shares, &e)
		}
		if ctx.Err() != nil {
			return Repricing{}, ctx.Err()
		}
		if err != nil {
			issue, _ := ratioIssue(err)
			switch {
			case sharesErr != nil && m != DividendYield:
				issue = "shares"
			case m == FloatCap && r.Totals != nil:
				issue = "missing_circulating"
			case errors.Is(err, ErrIncomparable) && m == DividendYield:
				issue = "tax_basis"
			case errors.Is(err, model.ErrNotCovered) && m == DividendYield:
				issue = "dividend_gap"
			case errors.Is(err, ErrMultipleClasses):
				issue = "multiple_classes"
			case errors.Is(err, ErrDividendHistory):
				issue = "unconfirmed_dividends"
			case errors.Is(err, model.ErrInvalidCurrency):
				issue = "currency"
			case errors.Is(err, ErrNegativeDenominator) && m == PE:
				issue = "loss"
			case errors.Is(err, ErrNegativeDenominator) && m == PB:
				issue = "negative_equity"
			case errors.Is(err, ErrNegativeDenominator) && m == PCF:
				issue = "negative_operating_cash"
			}
			e.Issue = issue
			r.Result.Failures = append(r.Result.Failures, q.failure(string(m)+"."+issue, err))
		}
		if e.Value != nil || e.Amount != nil {
			r.Result.Records = append(r.Result.Records, model.Record[Estimate]{Value: e})
		}
	}
	var err error
	r.Result, err = finishValuations(r.Result)
	return r, err
}

func (r *Repricing) loadShares(ctx context.Context, in PricingInputs) (*shareBasis, error) {
	if in.Totals != nil {
		if in.Capital != nil || in.FloatScope != "" {
			return nil, model.ErrInvalidRequest
		}
		return r.useTotals(*in.Totals)
	}
	if in.Capital == nil {
		return nil, model.ErrNotCovered
	}
	out, err := in.Capital.Shares(ctx, equity.ShareQuery{ID: r.ID, Date: r.Date, AsOf: r.AsOf, Class: r.Class, Scope: in.FloatScope})
	if err != nil {
		return nil, err
	}
	if len(out.Records) != 1 {
		return nil, model.ErrNotCovered
	}
	r.Shares = &out.Records[0].Value
	return &shareBasis{total: r.Shares.Total.Number, class: r.Shares.ClassTotal.Number, circulating: r.Shares.Circulating.Number}, nil
}

func (r *Repricing) estimate(ctx context.Context, in PricingInputs, shares *shareBasis, e *Estimate) error {
	count := shares.total
	e.Formula = "close * total_shares"
	if e.Metric == FloatCap {
		count = shares.circulating
		if count == nil {
			return model.ErrNotCovered
		}
		e.Formula = "close * circulating_shares"
	} else if count.Cmp(*shares.class) != 0 {
		return errors.Join(ErrMultipleClasses, model.ErrNotCovered)
	}
	cap, err := count.Mul(*r.Close.Normalized.Number)
	if err != nil {
		return err
	}
	if e.Metric == MarketCap || e.Metric == FloatCap {
		e.Value = &model.Value{Number: &cap, Currency: r.Currency, Unit: model.UnitCurrency}
		return nil
	}
	if in.Statements == nil {
		return model.ErrNotCovered
	}
	k := in.Report
	if k.ID != r.ID || k.Scope != Consolidated || k.Period.End > r.Date {
		return ErrIncomparable
	}
	if k.Currency != r.Currency {
		return model.ErrInvalidCurrency
	}
	metric := TTM
	var account Account
	switch e.Metric {
	case PE:
		account = ParentProfit
	case PB:
		account, metric = ParentEquity, Reported
	case PS:
		account = Revenue
	case PCF:
		account = OperatingCash
	}
	e.Formula = "market_cap / " + string(account) + "." + string(metric)
	amounts, err := in.Statements.Periods(ctx, PeriodQuery{Report: k, AsOf: r.AsOf, Account: account, Metrics: []PeriodMetric{metric}})
	if err != nil {
		return err
	}
	e.Amount = &amounts.Records[0].Value.Current
	switch e.Amount.Number.Sign() {
	case 0:
		return model.ErrDivisionByZero
	case -1:
		return ErrNegativeDenominator
	}
	multiple, err := cap.Quo(e.Amount.Number, 8, model.RoundHalfEven)
	if err != nil {
		return err
	}
	e.Value = &model.Value{Number: &multiple, Unit: model.UnitRatio}
	return nil
}

// 观察区间为 (上年同日, 估值日]，闰日回退到上年二月末。
func dividendWindow(d model.Date) model.DateRange {
	t, _ := time.Parse(time.DateOnly, string(d))
	prior := t.AddDate(-1, 0, 0)
	if prior.Month() != t.Month() {
		prior = prior.AddDate(0, 0, -1)
	}
	return model.DateRange{Start: model.Date(prior.AddDate(0, 0, 1).Format(time.DateOnly)), End: d}
}

func (r *Repricing) yield(ctx context.Context, in PricingInputs) (*model.Value, error) {
	window := dividendWindow(r.Date)
	r.Window = &window
	missing := errors.Join(ErrDividendHistory, model.ErrNotCovered)
	if in.Cash == nil {
		return nil, missing
	}
	c := *in.Cash
	if err := publishedBy(c.Published, r.AsOf); err != nil {
		return nil, err
	}
	if c.ID != r.ID || c.Class != r.Class || c.Dates.Validate() != nil || !c.Dates.Contains(window.Start) || !c.Dates.Contains(window.End) || strings.TrimSpace(c.Reference) == "" {
		return nil, missing
	}
	if err := announcedFor(c.Dates.End, c.Published); err != nil {
		if errors.Is(err, ErrPriceDate) {
			return nil, missing
		}
		return nil, errors.Join(ErrDividendHistory, err)
	}
	c.Published = clonePublication(c.Published)
	r.Cash = &c
	sum := new(big.Rat)
	if in.Actions != nil {
		entries, err := in.Actions.Events(ctx, equity.EventQuery{ID: r.ID, AsOf: r.AsOf, Dates: window, By: equity.ExDate, Kinds: []equity.Kind{equity.CashDividend}})
		for _, row := range entries.Records {
			r.Events = append(r.Events, row.Value)
		}
		if err != nil {
			return nil, err
		}
		for _, e := range r.Events {
			if e.Action.Amount.Currency != r.Currency {
				return nil, model.ErrInvalidCurrency
			}
			if e.Action.Tax != equity.Gross {
				return nil, ErrIncomparable
			}
			sum.Add(sum, e.PerShare)
		}
	}
	if c.NoCash != (len(r.Events) == 0) {
		return nil, missing
	}
	value, err := model.FromRat(sum.Quo(sum, r.Close.Normalized.Number.Rat()), 8, model.RoundHalfEven)
	if err != nil {
		return nil, err
	}
	return &model.Value{Unit: model.UnitRatio, Number: &value}, nil
}
