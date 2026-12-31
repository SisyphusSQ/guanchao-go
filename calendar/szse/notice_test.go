package szse_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar/szse"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// 人工构造的摘录结构。内容和时点均不用于说明实际历史安排。
const synthetic = `<!doctype html><html><head><title>合成标题</title></head><body>
<script>var str="一、休市安排";</script>
<h2>关于2000年部分节假日休市安排的通知</h2>
<div>时间：1999-12-20</div>
<p>各市场参与人：</p>
<p>一、休市安排</p>
<p>（一）元旦：1月1日（星期六）至1月2日（星期日）休市，1月3日（星期一）起照常开市。
另外，1月8日（星期六）为周末休市。</p>
<p>二、清算交收</p>
<p>深圳证券交易所</p><p>199&nbsp;9年12月20日</p></body></html>`

func TestNotice(t *testing.T) {
	f := source("2000-01", synthetic)
	f.Format = szse.HolidayHTML
	r, err := szse.Read(context.Background(), admission.PersonalCalendar, f)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, calendar.ErrGap) || len(r.Rows) != 4 || len(r.Issues) != 27 {
		t.Fatalf("仅应映射四个明示日期 %v", err)
	}
	if r.Calendar().Info().Origin != model.OriginDerived || r.Rows[0].Flag != "休市" || r.Rows[1].Number != 1 || r.Rows[0].Reason != "元旦" ||
		r.Rows[2].Status != calendar.Open || r.Rows[3].Status != calendar.Weekend {
		t.Fatal("通知原标记或日期映射有误")
	}
	if d, err := r.Calendar().Next("2000-01-01", false, asOf); err != nil || d.Date != "2000-01-03" {
		t.Fatal("复市日错误")
	}
	if _, err := r.Calendar().Next("2000-01-03", false, asOf); !errors.Is(err, calendar.ErrGap) {
		t.Fatal("不能用复市日推测以后安排")
	}
}

func TestNoticeNewYear(t *testing.T) {
	// 上年末与本年初都给出年份，复市日沿用标题年份。
	body := strings.Replace(synthetic, "1月1日（星期六）至1月2日",
		"1999年12月31日（星期五）至20 00年1月2日", 1)
	read := func(raw string) (szse.Result, error) {
		f := source("2000-01", raw)
		f.Format = szse.HolidayHTML
		return szse.Read(context.Background(), admission.PersonalCalendar, f)
	}
	r, err := read(body)
	if !errors.Is(err, calendar.ErrGap) || len(r.Rows) != 4 || r.Rows[0].Date != "2000-01-01" ||
		r.Rows[1].Date != "2000-01-02" || r.Rows[1].Status != calendar.Holiday ||
		r.Rows[2].Date != "2000-01-03" || r.Rows[2].Status != calendar.Open {
		t.Fatal("跨年条款应按实际年份校验，且只保留本月明示的安排", err)
	}
	for _, invalid := range []string{
		strings.Replace(body, "20 00年1月2日", "1月2日", 1),
		strings.Replace(body, "星期五", "星期六", 1),
		strings.Replace(body, "1999年12月31日（星期五）", "1998年12月31日（星期四）", 1),
	} {
		out, e := read(invalid)
		if !errors.Is(e, model.ErrInvalidTime) || out.Calendar() != nil {
			t.Fatal("跨年省略年份、错星期或不相邻年份不能被采纳", e)
		}
	}
}

func TestNoticeShortWeekdaysAcrossMonths(t *testing.T) {
	// 自编通知。两个自然月共用同一份年度安排，只取各月明示的日期。
	const notice = `<html><body>
<h2>关于2000年部分节假日休市安排的通知</h2><div>时间：1999-12-20</div>
<p>各市场参与人：</p><p>一、休市安排</p>
<p>（一）元旦：1月3日（周一）休市，1月4日（周二）起照常开市。</p>
<p>（二）春节：1月31日（周一）至2月2日（周三）休市，2月3日（周四）起照常开市。
另外，1月30日（周日）、2月5日（周六）为周末休市。</p>
<p>二、清算交收</p><p>深圳证券交易所</p><p>1999年12月20日</p></body></html>`
	jan, feb := source("2000-01", notice), source("2000-02", notice)
	jan.Format, feb.Format = szse.HolidayHTML, szse.HolidayHTML
	r, err := szse.Read(context.Background(), admission.PersonalCalendar, jan, feb)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, calendar.ErrGap) || len(r.Rows) != 8 {
		t.Fatalf("应保留八个明示日期和其他日期的缺口，得到 %d 条，%v", len(r.Rows), err)
	}
	c := r.Calendar()
	for date, want := range map[model.Date]calendar.Status{
		"2000-01-03": calendar.Holiday, "2000-01-04": calendar.Open,
		"2000-01-30": calendar.Weekend, "2000-01-31": calendar.Holiday,
		"2000-02-01": calendar.Holiday, "2000-02-02": calendar.Holiday,
		"2000-02-03": calendar.Open, "2000-02-05": calendar.Weekend,
	} {
		if day, err := c.Lookup(date, asOf); err != nil || day.Status != want {
			t.Errorf("%s 应为 %s，得到 %s，%v", date, want, day.Status, err)
		}
	}
	if d, err := c.Next("2000-01-30", false, asOf); err != nil || d.Date != "2000-02-03" {
		t.Fatal("跨月复市日错误", d.Date, err)
	}
	if _, err := c.Lookup("2000-02-04", asOf); !errors.Is(err, calendar.ErrGap) {
		t.Fatal("复市和周末补记之间仍然缺少依据", err)
	}
}

func TestNoticeMismatch(t *testing.T) {
	for _, tt := range []struct {
		old, new string
		want     error
	}{
		{"部分节假日休市安排", "港股通交易日有关安排", szse.ErrFormat},
		{"关于2000", "关于2001", szse.ErrMonth},
		{"时间：1999-12-20", "时间：1999-12-19", model.ErrInvalidTime},
		{"深圳证券交易所", "其他单位", szse.ErrFormat},
		{"1月2日（星期日）", "1月2日（星期五）", model.ErrInvalidTime},
		{"1月2日（星期日）", "1月2日（周五）", model.ErrInvalidTime},
		{"1月2日（星期日）", "1月2日（日）", szse.ErrFormat},
		{"周末休市", "未知调整", szse.ErrFormat},
	} {
		f := source("2000-01", strings.Replace(synthetic, tt.old, tt.new, 1))
		f.Format = szse.HolidayHTML
		r, err := szse.Read(context.Background(), admission.PersonalCalendar, f)
		if !errors.Is(err, tt.want) || r.Calendar() != nil {
			t.Errorf("不应接受 %s", tt.new)
		}
		if tt.old == "周末休市" && (r.Issues[0].Number != 2 || !strings.Contains(r.Rows[len(r.Rows)-1].Raw, tt.new)) {
			t.Fatal("未定位到第二个声明")
		}
	}
}
