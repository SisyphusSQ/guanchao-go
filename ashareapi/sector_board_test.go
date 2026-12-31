package ashareapi_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	a "github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	paidBoard = `{"ok":true,"tier":"standard","source":"test","endpoint":"sector",`
	paidRow   = `{"code":"pt01801085","name":"模拟#private","changePct":"3.07","mainNetInflow":"9007199254740993.25","mainNetInflow5d":"-2","mainNetInflow20d":"0","turnover":"140.11","turnoverRate":"0","upCount":"8/10","mainInflow":"1.0","mainOutflow":"2.0","leader":"模拟#private(3.12)","extra":"private"}`
)

func TestSectorBoardPositions(t *testing.T) {
	next := strings.Replace(paidRow, boardCode, "pt01801086", 1)
	// 两处同涨幅，来源也未声明并列规则。正文不能代替结构化行。
	body := paidBoard + `"reason":"https://example.test/?key=private","data":[{"code":"pt01801099"}],"structured":[` + paidRow + `,{"code":"BK0202"},` + next + `]}`
	c := fixtureAccount(t, a.SectorBoard, accountReply{"sector", 200, body})
	q := a.SectorBoardQuery{CheckCodes: []string{boardCode, "pt01801099"}}
	for _, codes := range [][]string{{"BK0202"}, {boardCode, boardCode}} {
		if _, err := gc.Query(t.Context(), c, a.SectorBoardEndpoint(), selectQuote, a.SectorBoardQuery{CheckCodes: codes}); !errors.Is(err, model.ErrInvalidRequest) {
			t.Fatal(err)
		}
	}
	r, e := gc.Query(t.Context(), c, a.SectorBoardEndpoint(), selectQuote, q)
	for _, cause := range []error{model.ErrPartial, model.ErrUnitMismatch, model.ErrTimeUncertain, a.ErrSectorBasis, a.ErrSectorBoardScope, model.ErrProtocol} {
		if !errors.Is(e, cause) {
			t.Fatalf("缺少 %v，结果 %v", cause, e)
		}
	}
	if len(r.Records) != 2 || r.Records[1].Value.Position != 3 || r.Records[1].Value.Code != "pt01801086" || r.Meta.Collected == nil || r.Meta.Precision != model.PrecisionUnknown || r.Meta.Coverage.Dates != nil {
		t.Fatal(r)
	}
	v := r.Records[0].Value
	if v.Code != boardCode || v.Position != 1 || v.Name != "模拟#private" || v.RawLeader != "模拟#private(3.12)" || v.RawUpCount != "8/10" || v.Conflict || v.ChangePercent.String() != "3.07" || v.RawMainNet.String() != "9007199254740993.25" || v.RawMainNet5D.String() != "-2" || v.RawMainNet20D.Sign() != 0 || v.RawTurnover.String() != "140.11" || v.RawTurnoverRate.Sign() != 0 || v.RawMainInflow.String() != "1.0" || v.RawMainOutflow.String() != "2.0" || v.Reason != "other" {
		t.Fatal("原报列或服务状态不符")
	}
	if raw, err := json.Marshal(r); err != nil || strings.Contains(string(raw)+fmt.Sprintf("%#v %v", v, v), "private") {
		t.Fatal("不应输出正文、来源原因或显示文本")
	}
	for _, f := range r.Failures {
		if f.Object == "pt01801099" && errors.Is(f.Err, model.ErrNotCovered) {
			return
		}
	}
	t.Fatal("未报告核对名单缺项")
}

func TestSectorBoardMissing(t *testing.T) {
	bad := strings.Replace(paidRow, `"changePct":"3.07"`, `"changePct":null`, 1)
	bad = strings.Replace(bad, `"mainInflow":"1.0"`, `"mainInflow":"--"`, 1)
	body := paidBoard + `"range_capped":true,"stale":true,"degraded":true,"stale_age_s":6,"retry_after_s":120,"structured":[` + paidRow + `,` + bad + `]}`
	c := fixtureAccount(t, a.SectorBoard, accountReply{"sector", 200, body})
	r, e := gc.Query(t.Context(), c, a.SectorBoardEndpoint(), selectQuote, a.SectorBoardQuery{})
	if len(r.Records) != 2 || !errors.Is(e, gc.ErrTruncated) || !errors.Is(e, gc.ErrKeyConflict) || !errors.Is(e, model.ErrParse) || !errors.Is(e, model.ErrRateLimited) {
		t.Fatal(e)
	}
	first, v := r.Records[0].Value, r.Records[1].Value
	if !first.Conflict || !v.Conflict || v.Position != 2 || v.ChangePercent != nil || v.RawMainInflow != nil || v.RawMainOutflow == nil || !v.ServiceStale || !v.Degraded || *v.ServiceAge != 6*time.Second || *v.RetryAfter != 120*time.Second {
		t.Fatal("重复与缺列处理")
	}
	if _, e = gc.Query(t.Context(), c, a.SectorBoardEndpoint(), selectQuote, a.SectorBoardQuery{}); !errors.Is(e, model.ErrRateLimited) {
		t.Fatal(e)
	}
}

func TestSectorBoardAccess(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		cause  error
	}{
		{"denied", 403, "", model.ErrUnauthorized}, {"limited", 429, "", model.ErrRateLimited},
		{"empty", 200, paidBoard + `"structured":[]}`, model.ErrNotCovered},
		{"cooling", 200, paidBoard + `"retry_after_s":60,"structured":[]}`, model.ErrRateLimited},
		{"body", 200, paidBoard + `"data":[` + paidRow + `]}`, model.ErrProtocol},
		{"free", 200, strings.Replace(paidBoard, "standard", "free", 1) + `"structured":[` + paidRow + `]}`, model.ErrProtocol},
		{"wrong", 200, strings.Replace(paidBoard, "sector", "minute", 1) + `"structured":[` + paidRow + `]}`, model.ErrProtocol},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fixtureAccount(t, a.SectorBoard, accountReply{"sector", tc.status, tc.body})
			r, e := gc.Query(t.Context(), c, a.SectorBoardEndpoint(), selectQuote, a.SectorBoardQuery{})
			if len(r.Records) != 0 || r.Empty() || !errors.Is(e, tc.cause) {
				t.Fatal(e, r)
			}
		})
	}
	c := fixtureAccount(t, a.SectorMinute)
	if err := gc.Check(c, a.SectorBoardEndpoint(), selectQuote, a.SectorBoardQuery{}); err == nil {
		t.Fatal("分钟产品不能开放整表")
	}
}

func TestSectorBoardClose(t *testing.T) {
	at, _ := model.ParseInstant("2026-02-27T15:10:00+08:00")
	got, _ := model.ParseInstant("2026-03-02T10:10:00+08:00")
	pct, _ := model.ParseDecimal("33.33")
	v := a.SectorBoardRow{AccountDelivery: a.AccountDelivery{Received: at, Upstream: "test"}, Zone: "Asia/Shanghai", Code: boardCode, Position: 2, ChangePercent: &pct}
	closedAt, _ := model.ParseInstant("2026-02-27T15:00:00+08:00")
	b := a.SectorClosingBasis{ClosedAt: closedAt, Code: v.Code, Position: v.Position, Received: at, Day: "2026-02-27", BaseDay: "2026-02-26", Published: model.Publication{At: &at}, Classification: "fixture", Version: "v1", Scope: "all"}
	before, after := model.DecimalFromInt(3), model.DecimalFromInt(4)
	base := a.SectorPrice{Code: boardCode, Zone: v.Zone, Upstream: v.Upstream, Date: b.BaseDay, Last: &before, Product: a.SectorDaily, Received: got}
	close := base
	close.Date, close.Last = b.Day, &after
	result, diff, e := v.CompareDaily(b, base, close, got.Time())
	if e != nil || result.Cmp(big.NewRat(100, 3)) != 0 || diff.Cmp(big.NewRat(-1, 300)) != 0 {
		t.Fatal(result, diff, e)
	}
	early, _ := model.ParseInstant("2026-02-27T09:40:00+08:00")
	beforeClose, earlier := v, b
	beforeClose.Received, earlier.Received = early, early
	if _, _, e := beforeClose.CompareDaily(earlier, base, close, got.Time()); !errors.Is(e, model.ErrInvalidTime) {
		t.Error("未到已核实收盘时间", e)
	}
	wrong := b
	wrong.Version = ""
	if _, _, e := v.CompareDaily(wrong, base, close, got.Time()); !errors.Is(e, a.ErrSectorBasis) {
		t.Fatal(e)
	}
	wrong = b
	wrong.Position++
	if _, _, e := v.CompareDaily(wrong, base, close, got.Time()); !errors.Is(e, a.ErrSectorBasis) {
		t.Fatal(e)
	}
	wrong = b
	wrong.Published = model.Publication{}
	if _, _, e := v.CompareDaily(wrong, base, close, got.Time()); !errors.Is(e, model.ErrTimeUncertain) {
		t.Fatal(e)
	}
	if _, _, e := v.CompareDaily(b, base, close, got.Time().Add(-time.Second)); !errors.Is(e, model.ErrInvalidTime) {
		t.Fatal(e)
	}
	for _, edit := range []func(*a.SectorPrice){
		func(p *a.SectorPrice) { p.Product = a.SectorQuote },
		func(p *a.SectorPrice) { p.Upstream = "another" },
		func(p *a.SectorPrice) { p.Date = "2026-02-26" },
		func(p *a.SectorPrice) { p.Code = "pt01801086" },
		func(p *a.SectorPrice) { p.ServiceStale = true },
	} {
		x := close
		edit(&x)
		if _, _, e := v.CompareDaily(b, base, x, got.Time()); e == nil {
			t.Fatal("不可比的原报被复算")
		}
	}
}

func TestSectorBoardMalformedBatchStop(t *testing.T) {
	queries := []a.SectorBoardQuery{{CheckCodes: []string{boardCode}}, {CheckCodes: []string{"pt01801086"}}}
	plan := gc.Pagination[a.SectorBoardQuery, a.SectorBoardRow]{Key: func(v a.SectorBoardRow) string { return v.Code }}
	for _, tc := range []struct{ name, signal string }{
		{"limit", `"reason":"rate_limited"`}, {"wait", `"retry_after_s":30`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fixtureAccount(t, a.SectorBoard, accountReply{"sector", 200, paidBoard + tc.signal + `,"structured":{}}`})
			items, err := gc.QueryBatch(t.Context(), c, a.SectorBoardEndpoint(), selectQuote, queries, plan)
			if !errors.Is(items[0].Err, model.ErrProtocol) || !errors.Is(items[0].Err, model.ErrRateLimited) ||
				!errors.Is(items[1].Err, gc.ErrBatchStopped) || !errors.Is(err, model.ErrRateLimited) {
				t.Fatal(items, err)
			}
		})
	}
}
