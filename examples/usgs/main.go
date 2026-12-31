// 示例只在显式选用个人研究后查 USGS 矿业年报，另行许可才读取当期官方 PDF。
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/usgs"
)

func main() {
	catalog := flag.Bool("personal-research", false, "已核实本人服务器的非商业研究用途")
	year := flag.Int("year", 2025, "年报出版年")
	pdf := flag.Bool("pdf", false, "已确认所选出版年的个人阅读权，示例仅接受核对过的 2025、2026 版本")
	flag.Parse()
	if !*catalog {
		fmt.Println("默认离线。目录和原件需分别选择。")
		return
	}
	if err := run(*year, *pdf); err != nil {
		fmt.Fprintln(os.Stderr, "未完成", model.ErrorKinds(err))
		os.Exit(1)
	}
}

// 目录后续可能更新。已核对的版本与目录不符时，只保留目录结果。
func permittedEdition(e usgs.Entry) bool {
	switch e.DOI {
	case "10.3133/mcs2025":
		return e.RevisedDate == "2025-03-03" && e.Edition == "Version 1.0: January 31, 2025; Version 1.1: February 25, 2025; Version 1.2: March 3, 2025"
	case "10.3133/mcs2026":
		return e.RevisedDate == "2026-05-27" && e.Edition == "Version 1.0: February 2026; Version 1.1: March 2026; Version 1.2: April 2026; Version 1.3: May 2026"
	}
	return false
}

func run(year int, pdf bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	cfg := usgs.Config{Transport: tr}
	if pdf {
		cfg.AllowPDF = func(_ context.Context, e usgs.Entry) bool {
			return permittedEdition(e)
		}
	}
	c, err := usgs.NewClient(cfg, guanchao.WithEnvironment(guanchao.Server))
	if err != nil {
		return err
	}
	sel := guanchao.Selection{Source: usgs.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	r, err := guanchao.Query(ctx, c, usgs.AnnualEndpoint(), sel, year)
	if err != nil {
		return err
	}
	if len(r.Records) != 1 {
		return model.ErrNotCovered
	}
	v := r.Records[0].Value
	fmt.Println(v.Publisher, v.Title, v.DOI, v.PublishedDate, v.RevisedDate, v.Edition, v.Received)
	if !pdf {
		return nil
	}
	f, err := usgs.OpenPDF(ctx, c, sel, v)
	if err != nil {
		return err
	}
	defer f.Close()
	n, err := io.Copy(io.Discard, f)
	if err != nil {
		return err
	}
	if n != f.Bytes {
		return model.ErrInvalidResult
	}
	fmt.Println("当前 PDF 字节数", n, "目录标注", v.PDFSize, "接收时间", f.Received)
	return nil
}
