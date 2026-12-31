package main

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func TestMyLedger(t *testing.T) {
	suite := providertest.Suite[stock.DailyRequest, stock.DailyInput]{
		Endpoint: stock.DailyEndpoint(), Selection: selection,
		Setup: func(*providertest.Recorder) (*guanchao.Client, error) { return register(openLedger) },
	}
	good := stock.DailyRequest{ID: id, Dates: model.DateRange{Start: "2024-04-01", End: "2024-04-02"}}
	missing := good
	missing.ID.Code = "000008"
	err := suite.Run(context.Background(),
		providertest.Case[stock.DailyRequest, stock.DailyInput]{
			Name: "two-days", Request: good, WantState: model.Complete, WantRows: 2, Stage: "map", Field: "close",
			Inspect: func(got model.Result[stock.DailyInput], _ error) error {
				v := got.Records[1].Value
				if got.Meta.Source != source || v.ID != id || v.Date != "2024-04-02" || v.Close.Number == nil || v.Close.Number.String() != "12.50" || v.Close.Currency != model.CurrencyCNY || v.Volume.Unit != model.UnitShare {
					return model.ErrData
				}
				return nil
			},
		},
		providertest.Case[stock.DailyRequest, stock.DailyInput]{
			Name: "missing-close", Request: stock.DailyRequest{ID: id, Dates: coverage},
			WantState: model.Partial, WantError: model.ErrData, WantRows: 2, Stage: "map", Field: "close",
			Inspect: func(got model.Result[stock.DailyInput], err error) error {
				if !errors.Is(err, model.ErrPartial) || len(got.Failures) != 1 || got.Failures[0].Coverage.Dates == nil || *got.Failures[0].Coverage.Dates != (model.DateRange{Start: "2024-04-03", End: "2024-04-03"}) {
					return model.ErrData
				}
				return nil
			},
		},
		providertest.Case[stock.DailyRequest, stock.DailyInput]{
			Name: "empty", Request: stock.DailyRequest{ID: id, Dates: model.DateRange{Start: "2024-04-06", End: "2024-04-07"}}, WantState: model.Complete,
		},
		providertest.Case[stock.DailyRequest, stock.DailyInput]{
			Name: "other-key", Request: missing, WantState: model.NotCovered, WantError: model.ErrNotCovered,
		})
	if err != nil {
		t.Fatal(err)
	}
}

type stream struct {
	io.Reader
	closed bool
}

func (s *stream) Close() error { s.closed = true; return nil }

type rowReader struct {
	reads  int
	cancel context.CancelFunc
	ctx    context.Context
}

func (r *rowReader) Read(p []byte) (int, error) {
	r.reads++
	switch r.reads {
	case 1:
		return copy(p, strings.SplitN(records, "\n", 2)[0]+"\n"), nil
	case 2:
		r.cancel()
		if r.ctx.Err() != nil {
			return 0, r.ctx.Err()
		}
		return 0, io.EOF
	default:
		return 0, io.EOF
	}
}

func TestStopAndClose(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reader := &rowReader{cancel: cancel}
	rows := &stream{Reader: reader}
	opens := 0
	c, err := register(func(req context.Context, key string) (io.ReadCloser, error) {
		opens++
		if key != "ledger-A07" {
			t.Fatal("存储键不符")
		}
		reader.ctx = req
		return rows, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := guanchao.Query(ctx, c, minute, selection, id); !errors.Is(err, model.ErrUnsupported) || opens != 0 {
		t.Fatal("未声明的周期不应访问存储")
	}
	q := stock.DailyRequest{ID: id, Dates: coverage}
	got, err := stock.QueryDaily(ctx, c, selection, q)
	if !errors.Is(err, context.Canceled) || !errors.Is(err, model.ErrPartial) || len(got.Result.Records) != 1 || !rows.closed || reader.reads != 2 || !errors.Is(reader.ctx.Err(), context.Canceled) {
		t.Fatalf("中断后已读记录或资源处理有误: %v, 已读 %d, 释放 %v", err, reader.reads, rows.closed)
	}
	if _, err := stock.QueryDaily(ctx, c, selection, q); !errors.Is(err, context.Canceled) || opens != 1 {
		t.Fatal("已取消的请求不应再打开存储")
	}
}

// 只注册一项自有文件能力，预检和取消不打开文件。
func TestOfflineServer(t *testing.T) {
	const use = guanchao.Server | guanchao.Offline
	c := guanchao.NewClient(guanchao.WithEnvironment(use))
	reads := 0
	p := provider{open: func(ctx context.Context, key string) (io.ReadCloser, error) {
		reads++
		return openLedger(ctx, key)
	}}
	scopes := []guanchao.Scope{{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Granularity: "day", Dates: &coverage}}
	ep := stock.DailyEndpoint()
	if err := guanchao.RegisterFor(c, ep, source, selection.Method, scopes, p, use); err != nil {
		t.Fatal(err)
	}
	offers := c.Discover(selection)
	if len(offers) != 1 || offers[0].Err != nil || offers[0].Environments != use {
		t.Fatal(offers)
	}
	q := stock.DailyRequest{ID: id, Dates: model.DateRange{Start: "2024-04-01", End: "2024-04-02"}}
	if err := guanchao.Check(c, ep, selection, q); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := stock.QueryDaily(ctx, c, selection, q); !errors.Is(err, context.Canceled) || reads != 0 {
		t.Fatal(err, reads)
	}
	r, err := stock.QueryDaily(t.Context(), c, selection, q)
	if err != nil || len(r.Result.Records) != 2 || reads != 1 {
		t.Fatal(err, reads)
	}
}
