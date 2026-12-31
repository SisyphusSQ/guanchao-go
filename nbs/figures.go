package nbs

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var (
	releaseDate = regexp.MustCompile(`（([0-9]{4})年([0-9]{1,2})月([0-9]{1,2})日）`)
	yearTitle   = regexp.MustCompile(`^([0-9]{4})年`)
	preliminary = regexp.MustCompile(`初步核算，(一季度|上半年|前三季度|全年)国内生产总值([0-9]+)亿元(?:，按不变价格计算，(比上年|同比)增长([0-9]+(?:\.[0-9]+)?)%)?`)
	final       = regexp.MustCompile(`经最终核实，([0-9]{4})年，GDP现价总量为([0-9]+)亿元(?:，[^。；]*；按不变价格计算，比上年增长([0-9]+(?:\.[0-9]+)?)%)?`)
	revision    = regexp.MustCompile(`修订后，([0-9]{4})年国内生产总值为([0-9]+)亿元，`)
)

// 累计数取同一订阅中经济运行发布稿的明文。初步核算结果表在 RSS 中可能已失去列分隔符，不能拆数字猜列。
func gdpPeriod(title, body string) model.DateRange {
	m := preliminary.FindStringSubmatch(body)
	if m == nil {
		return model.DateRange{}
	}
	if m[1] == "全年" {
		y := yearTitle.FindStringSubmatch(title)
		if y != nil {
			return period(y[1], 1, 12)
		}
		return model.DateRange{}
	}
	date := releaseDate.FindStringSubmatch(body)
	if date == nil || !strings.HasPrefix(title, m[1]) {
		return model.DateRange{}
	}
	return period(date[1], 1, map[string]int{"一季度": 3, "上半年": 6, "前三季度": 9}[m[1]])
}

func (v item) bulletin() (bulletin, []Series) {
	title := strings.TrimSpace(v.Title)
	kind, dates := classify(title)
	var series []Series
	var body string
	switch kind {
	case CPI:
		series = []Series{CPIYoY, CPIMoM}
	case PPI:
		series = []Series{PPIYoY, PPIMoM}
	case PMI:
		series = []Series{ManufacturingPMI, NonManufacturingPMI}
	case GDPFinal, GDPRevision:
		series = []Series{GDPCurrent, GDPYoY}
	case "":
		if !strings.Contains(v.Content, "初步核算") || !strings.Contains(v.Content, "国内生产总值") {
			return bulletin{}, nil
		}
		body = strings.Join(strings.Fields(v.Content), "")
		dates = gdpPeriod(title, body)
		if dates.End == "" {
			return bulletin{}, nil
		}
		kind, series = GDPPreliminary, []Series{GDPCurrent, GDPYoY}
	default:
		return bulletin{}, nil
	}
	if body == "" {
		body = strings.Join(strings.Fields(v.Content), "")
	}
	b := bulletin{Report: Report{Kind: kind, Period: dates}, body: body}
	r, err := v.identify(b.Report, zone)
	if err != nil {
		b.err = err
		return b, series
	}
	b.Report = r
	if kind != PMI && r.Published.Day < dates.End {
		b.err = model.ErrData
	}
	if kind == GDPPreliminary {
		day, _ := time.Parse(time.DateOnly, string(r.Published.Day))
		if !strings.Contains(body, "（"+day.Format("2006年1月2日")+"）") {
			b.err = model.ErrInvalidTime
		}
	}
	return b, series
}

func (b bulletin) value(s Series) (model.Value, *model.QueryError) {
	var n string
	switch b.Kind {
	case CPI, PPI:
		n = b.price(s)
	case PMI:
		n = b.pmi(s)
	case GDPPreliminary:
		m := preliminary.FindStringSubmatch(b.body)
		if m == nil {
			return model.Value{}, model.NewError(model.ErrParse, macro.ErrMissingValue)
		}
		n = m[2]
		if s == GDPYoY {
			if m[1] == "全年" && m[3] != "比上年" || m[1] != "全年" && m[3] != "同比" {
				return model.Value{}, model.NewError(model.ErrParse, macro.ErrMissingValue)
			}
			n = m[4]
		}
	case GDPFinal:
		if m := final.FindStringSubmatch(b.body); m != nil && m[1] == string(b.Period.End[:4]) {
			n = m[2]
			if s == GDPYoY {
				n = m[3]
			}
		}
	case GDPRevision:
		// 比初值增加的幅度不是与上年的同比。
		if s == GDPYoY {
			return model.Value{}, model.NewError(model.ErrNotCovered, macro.ErrMissingValue)
		}
		if m := revision.FindStringSubmatch(b.body); m != nil && m[1] == string(b.Period.End[:4]) {
			n = m[2]
		}
	}
	if n == "" {
		return model.Value{}, model.NewError(model.ErrParse, macro.ErrMissingValue)
	}
	unit, currency := model.UnitPercent, model.Currency("")
	if s == GDPCurrent {
		unit, currency = model.UnitHundredMillion, model.CurrencyCNY
	}
	v, err := model.ParseValue(n, unit, currency)
	if err != nil {
		return model.Value{}, model.NewError(model.ErrParse, err)
	}
	return v, nil
}

const change = `(?:(?:上涨|下降)[0-9]+(?:\.[0-9]+)?%|持平)`

var (
	movement      = regexp.MustCompile(`^(?:均|继续)?(?:由(?:上月)?` + change + `转为)?(` + change + `)(?:[，。；]|$)`)
	manufacturing = regexp.MustCompile(`(?:^|[^0-9])([0-9]{1,2}月份，)制造业采购经理指数（PMI）为([0-9]+(?:\.[0-9]+)?)%`)
	services      = regexp.MustCompile(`(?:^|[^0-9])([0-9]{1,2}月份，)非制造业商务活动指数为([0-9]+(?:\.[0-9]+)?)%`)
)

func (b bulletin) month() string {
	month, _ := strconv.Atoi(string(b.Period.End[5:7]))
	return strconv.Itoa(month) + "月份，"
}

func (b bulletin) pmi(s Series) string {
	if strings.Contains(b.body, "未经季节调整") || !strings.Contains(b.body, "经季节调整") && !strings.Contains(b.body, "均为季节调整后") {
		return ""
	}
	pattern := manufacturing
	if s == NonManufacturingPMI {
		pattern = services
	}
	match := pattern.FindStringSubmatch(b.body)
	if match == nil || match[1] != b.month() {
		return ""
	}
	return match[2]
}

// 只读取全国总项。遇到“由上月…转为…”取转折后的本月值，不把“降幅收窄”或购进价格算进出厂价格。
func (b bulletin) price(s Series) string {
	subject := "居民消费价格"
	if b.Kind == PPI {
		subject = "工业生产者出厂价格"
	}
	intro := string(b.Period.End[:4]) + "年" + b.month() + "全国" + subject
	tail, ok := strings.CutPrefix(b.body, intro)
	if !ok {
		return ""
	}
	tail = strings.TrimPrefix(tail, "和购进价格")
	var value string
	switch s {
	case CPIYoY:
		value, _ = strings.CutPrefix(tail, "同比")
	case CPIMoM:
		_, value, _ = strings.Cut(tail, "。"+b.month()+"全国"+subject+"环比")
	case PPIYoY, PPIMoM:
		label := "同比"
		if s == PPIMoM {
			label = "环比"
		}
		// 有的月报另起一句合报出厂和购进价格，有的在两个购进价格指标前先报出厂同比与环比。
		opening, next, _ := strings.Cut(tail, "。")
		first, purchase, both := strings.Cut(opening, "工业生产者购进价格")
		for clause := range strings.FieldsFuncSeq(first, func(c rune) bool { return c == '，' || c == '；' }) {
			if rest, found := strings.CutPrefix(clause, label); found {
				value = rest
				break
			}
			if !strings.HasPrefix(clause, "同比") && !strings.HasPrefix(clause, "环比") && !strings.HasPrefix(clause, "涨幅") && !strings.HasPrefix(clause, "降幅") {
				break
			}
		}
		// 同一比较期先列出厂和购进，再列另一比较期。只认紧邻处以全国总项开头的分句。
		if value == "" && both {
			if _, clause, found := strings.Cut(purchase, "；"); found {
				next = clause
			}
			for _, term := range []string{subject + label, subject + "和购进价格" + label + "均"} {
				if rest, found := strings.CutPrefix(next, term); found {
					value = rest
					break
				}
			}
		}
	}
	m := movement.FindStringSubmatch(value)
	if m == nil {
		return ""
	}
	if m[1] == "持平" {
		return "0"
	}
	if n, ok := strings.CutPrefix(m[1], "下降"); ok {
		return "-" + n
	}
	return strings.TrimPrefix(m[1], "上涨")
}
