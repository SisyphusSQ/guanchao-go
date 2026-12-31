package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func TestWholeQueryAndPage(t *testing.T) {
	sel, scope, meta := request()
	r := model.Result[string]{Meta: meta, Completeness: model.Complete}
	d, err := guanchao.Diagnose(sel, scope, r, nil)
	if err != nil || !d.Empty || d.Meta.Delay != nil {
		t.Fatal(err, d)
	}
	const marker = "private-request"
	p := guanchao.Page[string]{Result: r, Next: marker, Info: guanchao.PageInfo{Snapshot: marker}}
	d, err = p.Diagnose(sel, scope, nil)
	if err != nil || !d.PageOnly || d.Empty || !d.More || d.Truncated {
		t.Fatal(err, d)
	}
	checkSafe(t, d, marker)
	// 即使最后一页是空页，也不能从这一页单独断定整次结果为空。
	p.Next = ""
	d, err = p.Diagnose(sel, scope, nil)
	if err != nil || d.Empty || d.More {
		t.Fatal(err, d)
	}
	d, err = guanchao.Diagnose(sel, scope, model.Result[string]{}, model.ErrUnsupported)
	if err != nil || d.Empty || d.Source != sel.Source || d.Requested.Venue != scope.Venue || len(d.Issues) != 1 || d.Issues[0].Stage != "request" {
		t.Fatal(err, d)
	}
}

func TestDelayedAndPartial(t *testing.T) {
	sel, scope, meta := request()
	lag := 15 * time.Minute
	delayed := meta
	delayed.Delay = &lag
	unknown := meta
	unknown.Precision = model.PrecisionUnknown
	zero := time.Duration(0)
	meta.Delay = &zero
	const marker = "private-request"
	r := model.Result[stock.DailyInput]{Meta: meta, Completeness: model.Partial,
		Records: []model.Record[stock.DailyInput]{
			{Value: stock.DailyInput{Version: "v1", Status: stock.Provisional, Close: model.Value{Missing: model.MissingEmpty}}, Meta: &delayed},
			{Value: stock.DailyInput{Version: "v2", Status: stock.Final}, Meta: &unknown},
		},
		Failures: []model.Failure{
			{Coverage: meta.Coverage, Err: model.NewError(model.ErrNotCovered, guanchao.ErrTruncated)},
			{Coverage: meta.Coverage, Err: model.NewError(model.ErrData, &stock.FieldError{Field: "volume"})},
			{Coverage: meta.Coverage, Err: model.NewError(model.ErrUnauthorized, errors.Join(model.ErrTimeout, fmt.Errorf("https://%s.invalid/?signature=%s", marker, marker)))},
		},
	}
	d, err := guanchao.Diagnose(sel, scope, r, r.Err())
	if err != nil || d.Empty || !d.Truncated || len(d.Issues) != 3 || d.Issues[1].Field != "volume" || !slices.Contains(d.Kinds, model.ErrTimeout) || !slices.Contains(d.Kinds, model.ErrPartial) {
		t.Fatal(err, d)
	}
	first, second := d.Records[0], d.Records[1]
	if *d.Meta.Delay != 0 || *first.Meta.Delay != lag || *first.Final || !slices.Contains(first.Missing, "close") || second.Meta.Delay != nil || second.Meta.Precision != model.PrecisionUnknown || !*second.Final || second.Version != "v2" {
		t.Fatal(d)
	}
	checkSafe(t, d, marker)
}

func checkSafe(t *testing.T, d guanchao.Diagnostic, marker string) {
	t.Helper()
	b, err := json.Marshal(d)
	if err != nil || strings.Contains(string(b), marker) || strings.Contains(fmt.Sprintf("%#v", d), marker) {
		t.Fatal("公开诊断含私有数据或不能编码")
	}
}

func TestUnprovenDailyEnd(t *testing.T) {
	sel, scope, meta := request()
	page, err := stock.LimitDailyPage(guanchao.Page[stock.DailyInput]{
		Result: model.Result[stock.DailyInput]{Meta: meta, Completeness: model.Complete,
			Records: []model.Record[stock.DailyInput]{{Value: stock.DailyInput{}}}},
	}, 1, false)
	if err != nil || !errors.Is(page.Result.Err(), stock.ErrSourceLimit) {
		t.Fatal(err, page.Result.Err())
	}
	d, err := page.Diagnose(sel, scope, page.Result.Err())
	if err != nil || !d.Truncated || len(d.Issues) != 1 || d.Issues[0].Stage != "pagination" {
		t.Fatal(err, d)
	}
	// 请求在发送前因数量超限被拒绝时，并没有接收到被截断的末页。
	d, err = guanchao.Diagnose(sel, scope, model.Result[stock.DailyInput]{}, model.NewError(model.ErrInvalidRequest, stock.ErrSourceLimit))
	if err != nil || d.Truncated || len(d.Issues) != 1 || d.Issues[0].Stage != "request" {
		t.Fatal(err, d)
	}
}
