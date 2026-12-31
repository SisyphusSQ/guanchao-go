package tdx

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

var (
	days = model.DateRange{Start: "2024-02-28", End: "2024-03-01"}
	leap = model.DateRange{Start: "2024-02-29", End: "2024-02-29"}
	sh   = Member{ID: model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "600003"}, Name: "sh/lday/sh600003.day", Dates: days}
	sz   = Member{ID: model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000008"}, Name: "sz/lday/sz000008.day", Dates: days}
	bj   = Member{ID: model.InstrumentID{Market: model.MarketCN, Venue: model.VenueBJSE, Asset: model.AssetStock, Code: "920008"}, Name: "bj/lday/bj920008.day", Dates: days}
)

// 全部字节由测试构造。日期不代表该证券真实上市期或交易安排。
func sample(date uint32) []byte {
	var b []byte
	for _, word := range []uint32{date, 1001, 1020, 999, 1013, math.Float32bits(12345.67), 1227, 0x89abcdef} {
		b = binary.LittleEndian.AppendUint32(b, word)
	}
	return b
}

func input(b []byte) Input {
	member := sz
	member.Name = "sz000008.day"
	return Input{Reader: bytes.NewReader(b), Size: int64(len(b)), Format: Day, Layout: AShareDay32LE, Version: "synthetic-1", Members: []Member{member}}
}

func readTest(t *testing.T, in Input, m Member, dates model.DateRange) model.Result[Record] {
	t.Helper()
	if err := in.validate(); err != nil {
		t.Fatal(err)
	}
	page, err := in.fetch(context.Background(), Request{ID: m.ID, Dates: dates}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := page.Result.Validate(); err != nil {
		t.Fatal(err)
	}
	return page.Result
}

func TestSyntheticDay(t *testing.T) {
	a, b, c := sample(20240228), sample(20240229), sample(20240301)
	data := bytes.Join([][]byte{a, b, b, c}, nil)
	f, err := os.CreateTemp(t.TempDir(), "synthetic-*")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		t.Fatal(err)
	}
	in := input(data)
	in.Reader = f
	raw := readTest(t, in, sz, leap)
	if raw.Err() != nil || len(raw.Records) != 2 || raw.Records[1].Value.Offset != 64 || raw.Meta.Source != Source ||
		raw.Meta.Method != model.MethodFile || raw.Meta.Origin != model.OriginRaw || *raw.Meta.Coverage.Dates != leap {
		t.Fatal("单日选择、物理顺序或来源不符")
	}
	v := raw.Records[0].Value
	if v.Member != 1 || v.Number != 2 || v.Offset != 32 || v.Raw.Tail != 0x89abcdef || v.Raw.AmountBits != math.Float32bits(12345.67) {
		t.Fatal("定位或位型丢失")
	}
	page := dailyPage(raw)
	bar, err := stock.NormalizeDaily(page.Result.Records[0].Value)
	if err != nil || bar.ID != sz.ID || bar.Date != leap.Start || bar.Version != "synthetic-1" || bar.Basis != stock.Unadjusted || bar.Status != stock.Final {
		t.Fatal("日线身份、日期或口径不符")
	}
	if bar.Open.Source.Unit != model.UnitCent || bar.Open.Source.Number.String() != "1001" ||
		bar.Open.Normalized.Number.String() != "10.01" || bar.High.Normalized.Number.String() != "10.20" ||
		bar.Low.Normalized.Number.String() != "9.99" || bar.Close.Normalized.Number.String() != "10.13" ||
		bar.Volume.Source.Unit != model.UnitShare || bar.Volume.Normalized.Number.String() != "1227" ||
		bar.Amount.Source.Currency != model.CurrencyCNY || bar.Amount.Source.Unit != model.UnitCurrency ||
		bar.Amount.Normalized.Number.String() != "12345.669921875" {
		t.Fatal("未保留来源单位或换算损失精度")
	}
	partial := readTest(t, in, sz, model.DateRange{Start: "2024-02-01", End: "2024-03-02"})
	if partial.Completeness != model.Partial || !errors.Is(partial.Err(), model.ErrNotCovered) || *partial.Meta.Coverage.Dates != days ||
		len(partial.Failures) != 2 || partial.Failures[0].Coverage.Dates.End != "2024-02-27" || partial.Failures[1].Coverage.Dates.Start != "2024-03-02" {
		t.Fatal("越界请求遗漏首尾未覆盖区间")
	}
	if r := readTest(t, in, sz, model.DateRange{Start: "2020-01-01", End: "2020-01-01"}); r.Completeness != model.NotCovered {
		t.Fatal("历史未覆盖")
	}
}

func TestBadRecords(t *testing.T) {
	good := sample(20240229)
	for _, tt := range []struct {
		field string
		pos   int
		value uint32
		err   error
	}{
		{"date", 0, 20240230, model.ErrInvalidTime},
		{"coverage", 0, 20240601, model.ErrInvalidTime},
		{"open", 4, 0, model.ErrInvalidValue},
		{"high", 8, 1001, model.ErrInvalidValue},
		{"low", 12, 1050, model.ErrInvalidValue},
		{"close", 16, math.MaxUint32, ErrLayout},
		{"amount", 20, math.Float32bits(-1), model.ErrInvalidValue},
		{"amount", 20, 0x7fc00000, model.ErrInvalidValue},
		{"amount", 20, 0x7f800000, model.ErrInvalidValue},
		{"amount", 20, 1, model.ErrDecimalOverflow},
		{"volume", 24, math.MaxUint32, ErrLayout},
	} {
		bad := bytes.Clone(good)
		binary.LittleEndian.PutUint32(bad[tt.pos:], tt.value)
		r := readTest(t, input(bytes.Join([][]byte{good, bad, good}, nil)), sz, days)
		var loc *Location
		if r.Completeness != model.Partial || len(r.Records) != 2 || !errors.Is(r.Err(), tt.err) ||
			!errors.As(r.Err(), &loc) || loc.Field != tt.field || loc.Record != 2 || loc.Offset != 32 || loc.Raw == nil {
			t.Errorf("无法定位 %s 错误 %v, %v", tt.field, r.Err(), loc)
		}
	}
	for n := 1; n < 32; n++ {
		r := readTest(t, input(append(bytes.Clone(good), good[:n]...)), sz, days)
		var loc *Location
		if !errors.Is(r.Err(), io.ErrUnexpectedEOF) || !errors.As(r.Err(), &loc) || loc.Record != 2 || loc.Field != "length" || loc.Raw != nil || len(r.Records) != 1 {
			t.Fatalf("尾部 %d 字节被错误处理", n)
		}
	}
	binary.BigEndian.PutUint32(good, 20240229)
	if r := readTest(t, input(good), sz, days); r.Completeness != model.Failed || !errors.Is(r.Err(), model.ErrInvalidTime) {
		t.Fatal("错误字节序被接受")
	}
}

type forbidden struct{ t *testing.T }

func (f forbidden) ReadAt([]byte, int64) (int, error) {
	f.t.Fatal("未通过准入前访问了输入")
	return 0, io.EOF
}

func TestPendingDoesNotRead(t *testing.T) {
	in := input(sample(20240229))
	in.Reader = forbidden{t}
	c := guanchao.NewClient()
	if err := Register(c, in); err != nil {
		t.Fatal(err)
	}
	if caps := c.Capabilities(Source); len(caps) != 2 || !caps[0].Builtin || !caps[1].Builtin {
		t.Fatal("应绑定两个内置路径")
	}
	ctx := context.Background()
	use := admission.OwnInputs
	_, rawErr := Read(ctx, c, use, Request{ID: sz.ID, Dates: leap})
	_, fileErr := guanchao.Query(ctx, c, file, selection(use), Request{ID: sz.ID, Dates: leap})
	_, dailyErr := stock.QueryDaily(ctx, c, selection(use), stock.DailyRequest{ID: sz.ID, Dates: leap})
	for _, err := range []error{Check(sz.ID, use), rawErr, fileErr, dailyErr} {
		if !errors.Is(err, admission.ErrPending) || !errors.Is(err, model.ErrUnsupported) {
			t.Fatalf("拒绝原因不符 %v", err)
		}
	}
}
