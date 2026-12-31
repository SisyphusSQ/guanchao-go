package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/longbridge"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/reconcile"
	"github.com/SisyphusSQ/guanchao-go/v2/tdx"
)

// 在消费模块中用应用已核实的配置构造 settings，令牌由安全存储回调提供。
type settings struct {
	Request               reconcile.Request
	OnlineUse, FileUse    admission.Use
	Region                longbridge.Region
	Token                 func(context.Context) (string, error)
	Spec                  longbridge.Specification
	Path, Member, Version string
	Layout                tdx.Layout
	FileDates             model.DateRange
}

// 候选标识只用于预检。未获准前没有可用配置，不能把合成规格复制到此处。
func personal() settings {
	return settings{
		Region: longbridge.Global,
		Request: reconcile.Request{
			ID:    model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000001"},
			Dates: model.DateRange{Start: "2024-01-02", End: "2024-01-31"},
		},
	}
}

func live(ctx context.Context, p settings) (reconcile.Report, error) {
	var empty reconcile.Report
	q := p.Request
	request := stock.DailyRequest{ID: q.ID, Dates: q.Dates}
	online := guanchao.Selection{Source: longbridge.Source, Method: model.MethodOnline, Use: p.OnlineUse}
	local := guanchao.Selection{Source: tdx.Source, Method: model.MethodFile, Use: p.FileUse}

	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	var evidence []longbridge.Observation
	// 客户端只用于本次串行查询。核验原文仅留在内存，不打印。
	config := longbridge.Config{
		Region: p.Region, Token: p.Token, Transport: transport, PageDays: 7,
		Observe: func(o longbridge.Observation) { evidence = append(evidence, o) },
	}
	if p.Spec != (longbridge.Specification{}) {
		config.Specifications = []longbridge.Specification{p.Spec}
	}
	fileErr := tdx.Check(q.ID, p.FileUse)
	c, onlineErr := longbridge.NewClient(config)
	if onlineErr == nil {
		onlineErr = guanchao.Check(c, stock.DailyEndpoint(), online, request)
	}
	if fileErr != nil {
		fileErr = fmt.Errorf("tdx: %w", fileErr)
	}
	if onlineErr != nil {
		onlineErr = fmt.Errorf("longbridge: %w", onlineErr)
	}
	if err := errors.Join(fileErr, onlineErr); err != nil {
		return empty, err
	}
	if q.Validate() != nil || q.Calendar == nil || p.Token == nil || p.Spec.Validate() != nil || p.Spec.ID != q.ID ||
		!p.Spec.FinalDates.Contains(q.Dates.Start) || !p.Spec.FinalDates.Contains(q.Dates.End) ||
		p.Layout != tdx.AShareDay32LE || p.Path == "" || p.Version == "" || p.FileDates.Validate() != nil ||
		!p.FileDates.Contains(q.Dates.Start) || !p.FileDates.Contains(q.Dates.End) {
		return empty, model.ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}

	f, err := os.Open(p.Path)
	if err != nil {
		return empty, model.NewError(model.ErrParse, err)
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() {
		return empty, model.NewError(model.ErrParse, err)
	}
	format, name := tdx.Day, filepath.Base(p.Path)
	if p.Member != "" {
		format, name = tdx.ZIP, p.Member
	}
	in := tdx.Input{Reader: f, Size: stat.Size(), Format: format, Use: p.FileUse, Layout: p.Layout, Version: p.Version,
		Members: []tdx.Member{{ID: q.ID, Name: name, Dates: p.FileDates}}}
	if err := tdx.Register(c, in); err != nil {
		return empty, err
	}

	// 两次只读都使用同一文件句柄。保留坏记录位置，不尝试修复文件或切换来源。
	raw, rawErr := tdx.Read(ctx, c, p.FileUse, tdx.Request{ID: q.ID, Dates: q.Dates})
	if raw.Completeness == "" {
		return empty, rawErr
	}
	fileBars, barErr := stock.QueryDaily(ctx, c, local, request)
	if fileBars.Result.Completeness == "" {
		return empty, errors.Join(rawErr, barErr)
	}
	remote, remoteErr := stock.QueryDaily(ctx, c, online, request)
	if remote.Result.Completeness == "" {
		return empty, errors.Join(rawErr, barErr, remoteErr)
	}
	report, err := reconcile.Daily(q,
		reconcile.Online{Spec: p.Spec, Raw: evidence, Bars: remote},
		reconcile.File{Layout: p.Layout, Version: p.Version, Raw: raw, Bars: fileBars})
	return report, errors.Join(rawErr, barErr, remoteErr, err)
}
