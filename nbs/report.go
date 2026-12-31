package nbs

import (
	"cmp"
	"context"
	"encoding/xml"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ReportKind 区分各类新闻稿。PMI 通报包含多个指数，GDP 季度初步核算可能同时披露累计值。
type ReportKind string

const (
	CPI            ReportKind = "cpi"
	PPI            ReportKind = "ppi"
	PMI            ReportKind = "pmi"
	GDPPreliminary ReportKind = "gdp_preliminary"
	GDPFinal       ReportKind = "gdp_final"
	GDPRevision    ReportKind = "gdp_revision"
)

// Report 是引自国家统计局网站 www.stats.gov.cn 的一次发布索引。ID 取自 docId，
// Period 是标题指向的主统计期。PubDate 和 PubTime 原文可能有上下午歧义，不能当作时刻。
// Published 仅使用两者一致的发布日期。LocalDates 是该日在 Zone 的全部可能日期。
type Report struct {
	ID               string
	Kind             ReportKind
	Period           model.DateRange
	PubDate, PubTime string
	Published        model.Publication
	Zone             string
	LocalDates       model.DateRange
}

type item struct {
	ID      string `xml:"docId"`
	Link    string `xml:"link"`
	Source  string `xml:"source"`
	Channel string `xml:"channel"`
	Title   string `xml:"title"`
	PubDate string `xml:"pubDate"`
	PubTime string `xml:"pubTime"`
	Content string `xml:"content"`
}

var (
	monthly   = regexp.MustCompile(`^([0-9]{4})年([0-9]{1,2})月份?(居民消费价格|工业生产者出厂价格|中国采购经理指数运行情况)`)
	quarterly = regexp.MustCompile(`^([0-9]{4})年([一二三四])季度(和上半年|和全年)?国内生产总值初步核算结果$`)
	annual    = regexp.MustCompile(`^国家统计局关于(修订)?([0-9]{4})年国内生产总值(最终核实|数据)?的公告$`)
	link      = regexp.MustCompile(`^https://www\.stats\.gov\.cn/sj/zxfb/[0-9]{6}/t[0-9]{8}_([0-9]+)\.html$`)
)

func period(year string, firstMonth, months int) model.DateRange {
	y, _ := strconv.Atoi(year)
	start := time.Date(y, time.Month(firstMonth), 1, 0, 0, 0, 0, time.UTC)
	return model.DateRange{Start: model.Date(start.Format(time.DateOnly)), End: model.Date(start.AddDate(0, months, -1).Format(time.DateOnly))}
}

func classify(title string) (ReportKind, model.DateRange) {
	if m := monthly.FindStringSubmatch(title); m != nil {
		kind := CPI
		switch m[3] {
		case "中国采购经理指数运行情况":
			kind = PMI
		case "工业生产者出厂价格":
			kind = PPI
		}
		month, _ := strconv.Atoi(m[2])
		if month < 1 || month > 12 {
			return kind, model.DateRange{}
		}
		return kind, period(m[1], month, 1)
	}
	if m := quarterly.FindStringSubmatch(title); m != nil {
		firstMonth := map[string]int{"一": 1, "二": 4, "三": 7, "四": 10}[m[2]]
		return GDPPreliminary, period(m[1], firstMonth, 3)
	}
	if m := annual.FindStringSubmatch(title); m != nil {
		if m[1] == "修订" {
			return GDPRevision, period(m[2], 1, 12)
		}
		if m[3] == "最终核实" {
			return GDPFinal, period(m[2], 1, 12)
		}
	}
	return "", model.DateRange{}
}

func (v item) report(q ReleaseQuery) (Report, error) {
	var r Report
	title := strings.TrimSpace(v.Title)
	if title == "" || v.Channel != "数据发布" {
		return r, model.ErrProtocol
	}
	r.Kind, r.Period = classify(title)
	if r.Kind == "" {
		return Report{}, nil
	}
	return v.identify(r, q.Zone)
}

func (v item) publication() (model.Publication, error) {
	if v.Channel != "数据发布" {
		return model.Publication{}, model.ErrProtocol
	}
	if v.Source != "" && v.Source != "国家统计局" {
		return model.Publication{}, model.ErrNotCovered
	}
	match := link.FindStringSubmatch(v.Link)
	if match == nil || match[1] != v.ID {
		return model.Publication{}, model.ErrData
	}
	date, e1 := time.Parse(time.DateTime, v.PubDate)
	clock, e2 := time.Parse(time.DateTime, v.PubTime)
	if e1 != nil || e2 != nil || date.Format(time.DateOnly) != clock.Format(time.DateOnly) {
		return model.Publication{}, model.ErrInvalidTime
	}

	return model.Publication{Day: model.Date(date.Format(time.DateOnly)), Zone: zone}, nil
}

func (v item) identify(r Report, location string) (Report, error) {
	pub, err := v.publication()
	if err != nil {
		return Report{}, err
	}
	if r.Period.Validate() != nil {
		return Report{}, model.ErrData
	}
	r.ID, r.Zone, r.PubDate, r.PubTime = v.ID, location, v.PubDate, v.PubTime
	r.Published = pub
	// PMI 存在当月结束前即发布的实例。统计期末与发布日期各自保留。
	if r.Period.Start > r.Published.Day {
		return Report{}, model.ErrData
	}
	days, err := r.Published.DatesIn(location)
	r.LocalDates = days
	return r, err
}

func parseFeed(body []byte) ([]item, error) {
	var feed struct {
		XMLName  xml.Name `xml:"rss"`
		Channels []struct {
			Title string `xml:"title"`
			Link  string `xml:"link"`
			Items []item `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, model.ErrParse
	}
	if len(feed.Channels) != 1 || feed.Channels[0].Title != "数据发布" || feed.Channels[0].Link != channel {
		return nil, model.ErrProtocol
	}
	return feed.Channels[0].Items, nil
}

type feedValue interface {
	comparable
	key() (model.Date, string)
}

func (r Report) key() (model.Date, string) { return r.Published.Day, r.ID }

func compareFeed[T feedValue](a, b T) int {
	day, id := a.key()
	other, second := b.key()
	if d := cmp.Compare(day, other); d != 0 {
		return d
	}
	return cmp.Compare(id, second)
}

func decode[T feedValue](ctx context.Context, rows []item, convert func(item) (T, error), result *model.Result[T]) error {
	if len(rows) == 0 {
		result.Completeness = model.NotCovered
		return nil
	}
	var zero T
	reports := make(map[string]T)
	for i, v := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		r, err := convert(v)
		if err == nil && r == zero {
			continue
		}
		if err == nil {
			prev, seen := reports[v.ID]
			if !seen || prev == r {
				reports[v.ID] = r
				continue
			}
			// 同号异文不能按出现顺序择一；将该键标为冲突，后续同号也不能恢复。
			reports[v.ID] = zero
			err = guanchao.ErrKeyConflict
		}
		kind := model.ErrData
		if k, ok := err.(model.ErrorKind); ok {
			kind = k
		}
		result.Failures = append(result.Failures, model.Failure{Object: fmt.Sprintf("item.%d", i+1), Coverage: result.Meta.Coverage, Err: model.NewError(kind, err)})
	}
	for _, r := range reports {
		if r != zero {
			result.Records = append(result.Records, model.Record[T]{Value: r})
		}
	}
	slices.SortFunc(result.Records, func(a, b model.Record[T]) int {
		return compareFeed(a.Value, b.Value)
	})
	result.Completeness = model.Complete
	if len(result.Failures) > 0 {
		result.Completeness = model.Partial
		if len(result.Records) == 0 {
			result.Completeness = model.Failed
		}
	}
	return nil
}
