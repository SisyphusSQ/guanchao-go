package szse_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/admission"
	"github.com/SisyphusSQ/guanchao-go/calendar"
	"github.com/SisyphusSQ/guanchao-go/calendar/szse"
	"github.com/SisyphusSQ/guanchao-go/model"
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
