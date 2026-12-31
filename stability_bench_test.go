package guanchao_test

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

func BenchmarkBatch(b *testing.B) {
	const pages, size = 4, 16
	for _, n := range []int{8, 64, 512} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			queries := make([]dailyRequest, n)
			for i := range queries {
				q := sampleRequest()
				q.ID.Code = fmt.Sprintf("%06d", i+1)
				queries[i] = q
			}
			sent := 0
			c := eventClient(b, func(_ context.Context, q dailyRequest, cursor string) (eventPage, error) {
				num, err := guanchao.PageNumber(cursor)
				if err != nil {
					return eventPage{}, err
				}
				sent++
				rows := make([]event, size)
				for i := range rows {
					rows[i] = event{Day: q.Dates.Start, ID: q.ID.Code + "/" + strconv.Itoa((num-1)*size+i), Value: "12.34"}
				}
				p := eventResult(q, rows...)
				p.Info.Number, p.Info.More = num, num < pages
				return p, nil
			}, guanchao.WithPageLimit(pages))
			ctx := context.Background()
			plan := eventPlan{Key: eventKey}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				out, err := guanchao.QueryBatch(ctx, c, events, eventSource, queries, plan)
				if err != nil || len(out) != n {
					b.Fatal(err)
				}
				for _, item := range out {
					if len(item.Result.Records) != pages*size {
						b.Fatal("未读完")
					}
				}
			}
			b.StopTimer()
			if sent != n*pages*b.N {
				b.Fatal("请求次数异常", sent)
			}
			b.ReportMetric(float64(sent)*size/b.Elapsed().Seconds(), "rows/s")
		})
	}
}

func BenchmarkTable(b *testing.B) {
	for _, kind := range []string{"csv", "zip"} {
		for _, n := range []int{1000, 10000, 100000} {
			b.Run(kind+"/"+strconv.Itoa(n), func(b *testing.B) {
				var buf bytes.Buffer
				buf.WriteString("code,date,price\n")
				for i := range n {
					fmt.Fprintf(&buf, "%06d,2024-04-01,12.34\n", i)
				}
				opts := table.Options{Format: table.CSV, Columns: []table.Column{
					{Name: "code", Kind: table.Text}, {Name: "date", Kind: table.Date}, {Name: "price", Kind: table.Number}}}
				if kind == "zip" {
					var archive bytes.Buffer
					opts.Member = "quotes.csv"
					w := zip.NewWriter(&archive)
					member, err := w.Create(opts.Member)
					if err != nil {
						b.Fatal(err)
					}
					if _, err := member.Write(buf.Bytes()); err != nil {
						b.Fatal(err)
					}
					if err := w.Close(); err != nil {
						b.Fatal(err)
					}
					buf = archive
				}
				b.SetBytes(int64(buf.Len()))
				b.ReportAllocs()
				b.ResetTimer()
				for range b.N {
					out, err := table.Read(bytes.NewReader(buf.Bytes()), opts)
					if err != nil || len(out.Rows) != n {
						b.Fatal(err, len(out.Rows))
					}
				}
				b.StopTimer()
				b.ReportMetric(float64(n)*float64(b.N)/b.Elapsed().Seconds(), "rows/s")
				b.ReportMetric(float64(buf.Len()), "bytes/input")
			})
		}
	}
}
