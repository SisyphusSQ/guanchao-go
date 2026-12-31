package longbridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func TestCredentialsAndRedaction(t *testing.T) {
	const marker = "private-marker"
	for _, tc := range []struct {
		token func(context.Context) (string, error)
		want  guanchao.HTTPStage
	}{
		{nil, guanchao.HTTPMissingCredentials},
		{func(context.Context) (string, error) { return "", errors.New(marker) }, guanchao.HTTPCredentials},
		{func(context.Context) (string, error) { return marker + "\n", nil }, guanchao.HTTPCredentials},
	} {
		cfg := exampleConfig()
		cfg.Token = tc.token
		rec := providertest.NewRecorder(time.Time{})
		c := offline(t, cfg, rec, nil)
		_, err := stock.QueryDaily(context.Background(), c, fixtureSelection, request)
		var detail *guanchao.HTTPError
		if !errors.Is(err, model.ErrUnauthorized) || !errors.As(err, &detail) || detail.Stage != tc.want || len(rec.Calls()) != 0 {
			t.Fatalf("认证诊断不符 %v", err)
		}
		if strings.Contains(fmt.Sprintf("%+v %#v", err, detail), marker) {
			t.Fatal("泄露凭据")
		}
	}
	cfg := exampleConfig()
	rec := providertest.NewRecorder(time.Time{}, providertest.Reply{Status: 401, Body: `{"code":401003,"message":"private-marker"}`})
	c := offline(t, cfg, rec, nil)
	got, err := stock.QueryDaily(context.Background(), c, fixtureSelection, request)
	var business *BusinessError
	var detail *guanchao.HTTPError
	if !errors.Is(err, ErrExpired) || !errors.As(err, &detail) || detail.StatusCode != 401 || !errors.As(err, &business) || business.Code != 401003 {
		t.Fatal("未保留业务码与 HTTP 故障")
	}
	for _, v := range []any{cfg, got.Result, err, Observation{Volume: marker}} {
		b, e := json.Marshal(v)
		if e != nil || strings.Contains(fmt.Sprintf("%s %+v %#v", b, v, v), marker) {
			t.Fatal("诊断泄露原文")
		}
	}
}

func TestInterrupted(t *testing.T) {
	q := request
	q.Dates.End = "2000-01-06"
	rec := providertest.NewRecorder(time.Time{}, ok(success("000008.SZ", row("2000-01-01"))),
		providertest.Reply{Status: 429, Body: `{"code":301607}`})
	c := offline(t, exampleConfig(), rec, nil)
	got, err := stock.QueryDaily(context.Background(), c, fixtureSelection, q)
	var loc *Location
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrQuota) || !errors.Is(err, model.ErrRateLimited) || !errors.As(err, &loc) ||
		loc.Page != 2 || len(rec.Calls()) != 2 || len(got.Result.Records) != 1 || got.Result.Records[0].Meta.Collected == nil ||
		*got.Result.Failures[0].Coverage.Dates != (model.DateRange{Start: "2000-01-03", End: q.Dates.End}) {
		t.Fatal("中断后原有记录、未核实范围或错误分类错误")
	}
	invalid := strings.Replace(row("2000-01-01"), `"high":"10.58"`, `"high":"5.00"`, 1)
	rec = providertest.NewRecorder(time.Time{}, ok(success("000008.SZ", invalid, row("2000-01-02"))))
	c = offline(t, exampleConfig(), rec, nil)
	got, err = stock.QueryDaily(context.Background(), c, fixtureSelection, q)
	if !errors.Is(err, guanchao.ErrTruncated) || !errors.As(err, &loc) || loc.Field != "high" || loc.Row != 1 ||
		len(got.Result.Failures) != 2 || got.Result.Failures[1].Coverage.Dates.Start != "2000-01-03" {
		t.Fatal("坏行和未读取后缀应分别定位")
	}
}

func TestValidationBeforeTransport(t *testing.T) {
	cfg := exampleConfig()
	cfg.Transport = providertest.NewRecorder(time.Time{})
	cfg.Specifications[0].SharesPerLot = 0
	if _, err := NewClient(cfg); !errors.Is(err, ErrUnits) {
		t.Fatal("不能默认每手股数")
	}
	cfg.Specifications = nil
	cfg.Region = Region("https://invalid.example")
	if _, err := NewClient(cfg); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("不能指定任意地址")
	}
	cfg.Region = Global
	rec := providertest.NewRecorder(time.Time{})
	cfg.Token = func(context.Context) (string, error) { t.Fatal("提前读取凭据"); return "", nil }
	c := offline(t, cfg, rec, nil)
	if _, err := stock.QueryDaily(context.Background(), c, fixtureSelection, request); !errors.Is(err, ErrUnits) {
		t.Fatal("规格缺失")
	}
	cfg.Specifications = []Specification{exampleSpec(szID)}
	c = offline(t, cfg, rec, nil)
	q := request
	q.Dates.End = "2005-01-01"
	if _, err := stock.QueryDaily(context.Background(), c, fixtureSelection, q); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal("越过定稿边界")
	}
	if _, err := guanchao.QueryPage(context.Background(), c, stock.DailyEndpoint(), fixtureSelection, request, "2"); !errors.Is(err, guanchao.ErrCursor) {
		t.Fatal("越界页码")
	}
	if len(rec.Calls()) > 0 {
		t.Fatal("拒绝前进行了网络调用")
	}
}

func TestSourceLimit(t *testing.T) {
	cfg := exampleConfig()
	cfg.PageDays = 0
	q := request
	q.Dates.End, _ = q.Dates.Start.AddDays(999)
	rows := make([]string, 1000)
	for i := range rows {
		day, _ := q.Dates.Start.AddDays(i)
		rows[i] = row(string(day))
	}
	rec := providertest.NewRecorder(time.Time{}, ok(success("000008.SZ", rows...)))
	c := offline(t, cfg, rec, nil)
	got, err := guanchao.Query(context.Background(), c, stock.DailyEndpoint(), fixtureSelection, q)
	if err != nil || len(got.Records) != 1000 {
		t.Fatal("日期齐全但误报上限")
	}
	rows[999] = rows[998]
	rec = providertest.NewRecorder(time.Time{}, ok(success("000008.SZ", rows...)))
	c = offline(t, cfg, rec, nil)
	got, err = guanchao.Query(context.Background(), c, stock.DailyEndpoint(), fixtureSelection, q)
	if !errors.Is(err, stock.ErrSourceLimit) || got.Completeness != model.Partial {
		t.Fatal("触及上限不能靠重复日期证明已完整")
	}
}
