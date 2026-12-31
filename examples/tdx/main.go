// 示例在打开文件前核对准入。只读取显式指定的一个标的、一天，不扫描目录。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/tdx"
)

func main() {
	if err := run(); err != nil {
		if errors.Is(err, admission.ErrPending) {
			fmt.Fprintln(os.Stderr, "s23 盘后文件仍待准入，未打开文件。")
		} else {
			var loc *tdx.Location
			if errors.As(err, &loc) {
				fmt.Fprintln(os.Stderr, loc)
			} else {
				fmt.Fprintln(os.Stderr, err)
			}
		}
		os.Exit(1)
	}
}

func run() error {
	file := flag.String("file", "", "已获准的本地文件路径")
	member := flag.String("member", "", "ZIP 内相对路径。裸文件省略")
	version := flag.String("version", "", "已核实的公开文件版本")
	layout := flag.String("layout", "", "已核实的未复权定稿布局")
	purpose := flag.String("use", "", "已确认的文件和日线用途")
	code := flag.String("id", "", "完整证券标识")
	first := flag.String("from", "", "文件覆盖开始日")
	last := flag.String("to", "", "文件覆盖结束日")
	day := flag.String("day", "", "抽验日期")
	show := flag.Bool("show", false, "获准后在私人终端显示抽验值")
	flag.Parse()

	id, err := model.ParseInstrumentID(*code)
	if err != nil {
		return model.ErrInvalidRequest
	}
	use := admission.Use(*purpose)
	if err := tdx.Check(id, use); err != nil {
		return err
	}
	dates := model.DateRange{Start: model.Date(*first), End: model.Date(*last)}
	date, err := model.ParseDate(*day)
	if err != nil || dates.Validate() != nil || !dates.Contains(date) || *file == "" || *version == "" || tdx.Layout(*layout) != tdx.AShareDay32LE {
		return model.ErrInvalidRequest
	}

	f, err := os.Open(*file)
	if err != nil {
		return model.NewError(model.ErrParse, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return model.NewError(model.ErrParse, err)
	}
	format, name := tdx.Day, filepath.Base(*file)
	if *member != "" {
		format, name = tdx.ZIP, *member
	}
	c := guanchao.NewClient()
	if err := tdx.Register(c, tdx.Input{
		Reader: f, Size: info.Size(), Format: format, Layout: tdx.Layout(*layout), Version: *version, Use: use,
		Members: []tdx.Member{{ID: id, Name: name, Dates: dates}},
	}); err != nil {
		return err
	}
	ctx := context.Background()
	one := model.DateRange{Start: date, End: date}
	raw, err := tdx.Read(ctx, c, use, tdx.Request{ID: id, Dates: one})
	if err != nil {
		return err
	}
	result, err := stock.QueryDaily(ctx, c, guanchao.Selection{Source: tdx.Source, Method: model.MethodFile, Use: use},
		stock.DailyRequest{ID: id, Dates: one, Expected: []model.Date{date}})
	if err != nil {
		return err
	}
	fmt.Printf("原记录 %d 条，唯一日线 %d 条，完全重复 %d 条\n", len(raw.Records), len(result.Result.Records), len(result.Duplicates))
	if *show {
		for _, r := range raw.Records {
			fmt.Printf("偏移 %d，成交额原位型 0x%08x\n", r.Value.Offset, r.Value.Raw.AmountBits)
		}
		for _, r := range result.Result.Records {
			v := r.Value
			fmt.Printf("开高低收（元） %s %s %s %s，成交量（股） %s，成交额（元） %s\n",
				v.Open.Normalized.Number, v.High.Normalized.Number, v.Low.Normalized.Number, v.Close.Normalized.Number,
				v.Volume.Normalized.Number, v.Amount.Normalized.Number)
		}
	}
	return nil
}
