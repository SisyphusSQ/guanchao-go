// 演示使用自编证据；-live 只尝试正式路径，拒绝时不会改用示例数据。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/longbridge"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/reconcile"
	"github.com/SisyphusSQ/guanchao-go/v2/tdx"
)

func main() {
	real := flag.Bool("live", false, "只使用获准的个人在线账户和本地文件")
	flag.Parse()
	ctx := context.Background()
	var r reconcile.Report
	var err error
	if *real {
		p := personal()
		r, err = live(ctx, p)
		if errors.Is(err, admission.ErrPending) {
			fmt.Fprintln(os.Stderr, "正式对账未执行，准入待核，未打开文件、取令牌或发送请求。")
			os.Exit(1)
		}
		if len(r.Days) > 0 {
			fmt.Println("本机对账用途", p.OnlineUse, p.FileUse, p.Region, "文件声明范围", p.FileDates)
		}
	} else {
		fmt.Println("合成输入，仅核验算法")
		r, err = demo(ctx)
	}
	if len(r.Days) > 0 {
		show(r)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "未完成核对，请检查准入、配置和差异记录。")
		if len(r.Days) == 0 {
			location(err)
		}
		os.Exit(1)
	}
}

func show(r reconcile.Report) {
	fmt.Println(r.ID, r.Dates, r.AsOf, r, "开市日", r.OpenDays, "布局", r.Layout)
	fmt.Println("已确认定稿范围", r.Spec.FinalDates, "规格依据", r.Spec.Evidence)
	if r.Spec.VolumeUnit == model.UnitLot {
		fmt.Println("每手股数", r.Spec.SharesPerLot)
	}
	if r.Calendar != nil {
		fmt.Println("日历", r.Calendar.Source, r.Calendar.Zone, r.Calendar.Dates)
	}
	for _, src := range []reconcile.Source{r.Online, r.File} {
		fmt.Println(src.Meta, src.Version, *src.Meta.Coverage.Dates, src.Completeness,
			"原行", src.Rows, "唯一", src.Unique, "重复", src.Duplicates, "冲突日", src.ConflictDays)
		if src.ReadCompleteness != "" {
			fmt.Println("文件原始读取", src.ReadCompleteness)
		}
		for i, failures := range [][]model.Failure{src.Failures, src.ReadFailures} {
			for _, f := range failures {
				fmt.Println([]string{"日线", "原始读取"}[i], "影响范围", *f.Coverage.Dates, f.Object, f.Err.Kind)
				location(f.Err)
			}
		}
	}
	for _, d := range r.Days {
		fmt.Println(d.Date, d.Status, d.CalendarVersion, "日历未知", d.CalendarError != nil,
			"整日停牌", d.Halt != "", "应报", d.Expected, "意外记录", d.Unexpected, "未解决", d.Unresolved)
		for _, o := range d.Observations {
			fmt.Println("在线页/行", o.Page, o.Row)
		}
		for _, v := range d.Records {
			fmt.Println("成员/记录/偏移", v.Member, v.Number, v.Offset)
		}
		for i, e := range []reconcile.Entry{d.Online, d.File} {
			side := []string{"online", "file"}[i]
			fmt.Println(side, "缺行", e.Missing, "故障范围内", e.Affected, "重复", len(e.Duplicates), "冲突", len(e.Conflicts), e.Issues)
		}
		for _, f := range d.Fields {
			fmt.Println(d.Date, f.Name, f.Online.Source.Unit, f.File.Source.Unit, "原小数位", f.Online.Source.Number.Scale(), f.File.Source.Number.Scale(),
				"归一为", f.Online.Normalized.Unit, f.Online.Normalized.Currency, f.Verdict)
		}
	}
}

func location(err error) {
	var f *tdx.Location
	if errors.As(err, &f) {
		fmt.Println(f)
	}
	var p *longbridge.Location
	if errors.As(err, &p) {
		fmt.Println(p)
	}
}
