// 无参数时只使用人工构造的闰月。导入本人合法取得的深市日历时显式指定各个参数。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar/szse"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func main() {
	if err := run(); err != nil {
		var loc *szse.Location
		if errors.As(err, &loc) {
			fmt.Fprintln(os.Stderr, loc)
		} else {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(1)
	}
}

func run() error {
	name := flag.String("file", "", "本人合法取得的本地原件")
	format := flag.String("format", "", "month-json 或 holiday-html")
	use := flag.String("use", "", "已核对的日历用途")
	month := flag.String("month", "", "业务年月 YYYY-MM")
	publication := flag.String("published", "", "发布日期 YYYY-MM-DD")
	version := flag.String("version", "", "公开文件版本")
	note := flag.String("note-field", "", "已核对的逐日说明字段名，可省略")
	count := flag.Int("trading-days", 0, "独立核实的全市场当月交易日数，仅与通知合用")
	countMonth := flag.String("count-month", "", "日数对应月份 YYYY-MM")
	countVersion := flag.String("count-version", "", "全市场月交易日数的依据版本")
	confirmed := flag.String("confirmed", "", "两份依据核齐的日期 YYYY-MM-DD")
	target := flag.String("day", "", "抽验日 YYYY-MM-DD")
	cutoff := flag.String("as-of", "", "查询截止时刻 RFC3339")
	flag.Parse()
	if flag.NFlag() == 0 && flag.NArg() == 0 {
		fmt.Println("合成样本，仅演示本地导入")
		r, err := szse.Read(context.Background(), admission.PersonalCalendar, synthetic())
		return inspect(r, err, "2000-02-10", time.Date(2000, 3, 1, 0, 0, 0, 0, time.UTC))
	}
	purpose := admission.Use(*use)
	if err := szse.Check(purpose); err != nil {
		return err
	}
	date, err := model.ParseDate(*target)
	if err != nil {
		return model.ErrInvalidRequest
	}
	asOf, err := time.Parse(time.RFC3339, *cutoff)
	if err != nil {
		return model.ErrInvalidRequest
	}
	f, err := os.Open(*name)
	if err != nil {
		return model.NewError(model.ErrParse, err)
	}
	defer f.Close()
	file := szse.File{
		Reader: f, Market: model.MarketCN, Venue: model.VenueXSHE, Format: szse.Format(*format),
		Month: *month, Published: model.Date(*publication), Version: *version, NoteField: *note,
	}
	ctx := context.Background()
	var result szse.Result
	if *count != 0 || *countMonth != "" || *countVersion != "" || *confirmed != "" {
		result, err = szse.ReadConfirmed(ctx, purpose, szse.ConfirmedMonth{Notice: file, Month: *countMonth, TradingDays: *count, CountVersion: *countVersion, Confirmed: model.Date(*confirmed)})
	} else {
		result, err = szse.Read(ctx, purpose, file)
	}
	return inspect(result, err, date, asOf)
}

func inspect(result szse.Result, importErr error, day model.Date, asOf time.Time) error {
	ctx := context.Background()
	c := result.Calendar()
	if c == nil {
		return importErr
	}
	opens, coverageErr := c.TradingDays(ctx, c.Info().Dates, asOf)
	fmt.Printf("已确认开市 %d 天，导入问题 %d 项，查询完整性 %s\n", len(opens.Records), len(result.Issues), opens.Completeness)
	d, dayErr := c.Lookup(day, asOf)
	if dayErr == nil {
		fmt.Printf("当日安排 %s\n", d.Status)
	}
	prev, prevErr := c.Previous(day, false, asOf)
	if prevErr == nil {
		fmt.Println("前一交易日", prev.Date)
	}
	next, nextErr := c.Next(day, false, asOf)
	if nextErr == nil {
		fmt.Println("后一交易日", next.Date)
	}
	return errors.Join(importErr, coverageErr, dayErr, prevErr, nextErr)
}

func synthetic() szse.File {
	// 标记按自然日逐个给出，不代表历史市场安排。
	flags := "00011001100010000110100101101"
	var rows []string
	for i, v := range flags {
		rows = append(rows, fmt.Sprintf(`{"jyrq":"2000-02-%02d","jybz":"%c"}`, i+1, v))
	}
	return szse.File{
		Reader: strings.NewReader(`{"data":[` + strings.Join(rows, ",") + `]}`), Format: szse.MonthJSON,
		Market: model.MarketCN, Venue: model.VenueXSHE, Month: "2000-02", Published: "1999-12-20", Version: "synthetic-1",
	}
}
