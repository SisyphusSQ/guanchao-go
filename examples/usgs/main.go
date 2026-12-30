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

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/admission"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/usgs"
)

func main() {
	catalog := flag.Bool("personal-research", false, "已核实本人服务器的非商业研究用途")
	pdf := flag.Bool("pdf", false, "已确认本次个人阅读权，只核 USGS 2025 年报当前 PDF")
	flag.Parse()
	if !*catalog {
		fmt.Println("默认离线。目录和原件需分别选择。")
		return
	}
	if err := run(*pdf); err != nil {
		fmt.Fprintln(os.Stderr, "未完成", model.ErrorKinds(err))
		os.Exit(1)
	}
}

func run(pdf bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	cfg := usgs.Config{Transport: tr}
	if pdf {
		cfg.AllowPDF = func(_ context.Context, e usgs.Entry) bool {
			return e.DOI == "10.3133/mcs2025" && e.RevisedDate == "2025-03-03" && e.Edition == "Version 1.0: January 31, 2025; Version 1.1: February 25, 2025; Version 1.2: March 3, 2025"
		}
	}
	c, err := usgs.NewClient(cfg, guanchao.WithEnvironment(guanchao.Server))
	if err != nil {
		return err
	}
	sel := guanchao.Selection{Source: usgs.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}
	r, err := guanchao.Query(ctx, c, usgs.AnnualEndpoint(), sel, 2025)
	if err != nil {
		return err
	}
	if len(r.Records) != 1 {
		return model.ErrNotCovered
	}
	v := r.Records[0].Value
	fmt.Println(v.Publisher, v.Title, v.DOI, v.PublishedDate, v.RevisedDate, v.Received)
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
