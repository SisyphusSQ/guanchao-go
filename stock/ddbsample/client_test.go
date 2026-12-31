package ddbsample

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

// 仅使用自编数据。另一个大成员隔开目标和目录，整包或越界读取都会使测试失败。
func sampleArchive(t *testing.T) ([]byte, archive) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, item := range []struct{ name, body string }{
		{"2013/20130104/SZ000001_20130104.csv", "市场代码,证券代码,时间,最新价,成交笔数,成交额,成交量,方向,买一价\nSZ,000001,2013-01-04 09:30:00,10.00,0,0,0,S,9.98\nSZ,000001,2013-01-04 09:30:00,10.10,1,,1,B,10\nSZ,000001,2013-01-04 09:30:01,10.10,1,1010,1,B,10\n"},
		{"other", strings.Repeat("x", 4096)},
	} {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: item.name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		gbk, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(item.body))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(gbk); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	return raw, archive{size: int64(len(raw)), tail: 1024, digest: fmt.Sprintf("%x", sha256.Sum256(raw[len(raw)-1024:]))}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

var sampleID = model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000001"}
var research = guanchao.Selection{Source: Source, Method: model.MethodOnline, Use: admission.PersonalResearch}

func TestSingleMember(t *testing.T) {
	data, ref := sampleArchive(t)
	var requests int
	tr := transportFunc(func(req *http.Request) (*http.Response, error) {
		requests++
		var a, b int
		_, err := fmt.Sscanf(req.Header.Get("Range"), "bytes=%d-%d", &a, &b)
		if err != nil || a < 0 || b < a || b >= len(data) || b-a >= 1024 || req.URL.String() != url || req.Method != "GET" {
			t.Fatal("unexpected request", req.URL, req.Header)
		}
		h := make(http.Header)
		h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", a, b, len(data)))
		return &http.Response{StatusCode: 206, Header: h, Body: io.NopCloser(bytes.NewReader(data[a : b+1]))}, nil
	})
	c, err := newClient(tr, ref, 0)
	if err != nil {
		t.Fatal(err)
	}
	q := Window(sampleID)
	q.Times.Start = q.Times.Start.Add(9*time.Hour + 30*time.Minute)
	q.Times.End = q.Times.Start.Add(time.Second)
	got, err := stock.QueryTradeDetails(t.Context(), c, research, q)
	if err != nil || len(got.Result.Records) != 2 || requests != 3 || got.Total != nil || got.CoverageVerified || got.SummaryChecked {
		t.Fatalf("requests %d, records %d, err %v", requests, len(got.Result.Records), err)
	}
	a, b := got.Result.Records[0].Value, got.Result.Records[1].Value
	if a.Volume.Unit != model.UnitLot || a.Amount.Currency != model.CurrencyCNY || a.Amount.Number.Sign() != 0 || a.Count == nil || *a.Count != 0 ||
		b.Amount.Missing != model.MissingEmpty || b.Fields["买一价"] != "10" || b.RawDirection != "B" ||
		got.Missing != (stock.TradeDetailMissing{Sequence: 2, Grain: 2, Direction: 2, Amount: 1}) {
		t.Fatal(got.Missing, a, b)
	}
	q.ID.Code = "000002"
	if _, err := stock.QueryTradeDetails(t.Context(), c, research, q); !errors.Is(err, model.ErrNotCovered) || requests != 4 {
		t.Fatal(requests, err)
	}
	q.ID = sampleID
	q.Times.Start = q.Times.Start.Add(time.Hour)
	q.Times.End = q.Times.Start.Add(time.Second)
	got, err = stock.QueryTradeDetails(t.Context(), c, research, q)
	if err != nil || len(got.Result.Records) != 0 || got.CoverageVerified || got.SummaryChecked {
		t.Fatal("empty window", got, err)
	}
}

func TestScopeBeforeNetwork(t *testing.T) {
	tr := transportFunc(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected network"); return nil, nil })
	c, err := newClient(tr, tutorial, 0)
	if err != nil {
		t.Fatal(err)
	}
	w := Window(sampleID)
	sel := research
	sel.Use = ""
	if _, err := stock.QueryTradeDetails(t.Context(), c, sel, w); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := stock.QueryTradeDetails(ctx, c, research, w); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	w.Version = "other"
	if _, err := stock.QueryTradeDetails(t.Context(), c, research, w); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(err)
	}
}

func TestRefuseUnexpectedArchive(t *testing.T) {
	data, ref := sampleArchive(t)
	for _, test := range []struct {
		name   string
		status int
		want   error
	}{
		{"forbidden", 403, model.ErrUnauthorized}, {"limit", 429, model.ErrRateLimited}, {"redirect", 302, model.ErrProtocol},
		{"full", 200, model.ErrProtocol}, {"wrong-range", 206, model.ErrProtocol},
	} {
		t.Run(test.name, func(t *testing.T) {
			requests := 0
			tr := transportFunc(func(*http.Request) (*http.Response, error) {
				requests++
				return &http.Response{StatusCode: test.status, Header: http.Header{"Content-Range": {"bytes 0-1/3"}}, Body: io.NopCloser(strings.NewReader("private"))}, nil
			})
			c, err := newClient(tr, ref, 0)
			if err != nil {
				t.Fatal(err)
			}
			got, err := stock.QueryTradeDetails(t.Context(), c, research, Window(sampleID))
			if !errors.Is(err, test.want) || strings.Contains(err.Error(), "private") || requests != 1 || len(got.Result.Records) != 0 {
				t.Fatal(requests, err)
			}
		})
	}
	for _, i := range []int{len(data) - 1, 100} {
		corrupt := bytes.Clone(data)
		corrupt[i] ^= 1
		body, err := ref.extract("2013/20130104/SZ000001_20130104.csv", func(a, n int64) ([]byte, error) { return corrupt[a : a+n], nil })
		if !errors.Is(err, model.ErrProtocol) || body != nil {
			t.Fatal(i, err)
		}
	}
}
