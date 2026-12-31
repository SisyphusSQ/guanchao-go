// Package szse 导入使用者有权手动取得的深交所普通交易日历和休市通知。
// 它不能核验文件的真实性，不访问网络，也不按星期补日。
package szse

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"time"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// Source 表示深交所普通日历资料。
	Source = "s15"
	// Zone 为日历和仅有日期的发布信息的时区。
	Zone    = "Asia/Shanghai"
	maxFile = 1 << 20
)

// Format 必须与所持文件的实际字段含义逐一核对。
type Format string

const (
	// MonthJSON 只读已独立确认 jyrq 和 jybz 语义的逐日 JSON。公开观察格式尚待原件核验。
	MonthJSON Format = "month-json"
	// HolidayHTML 仅从已适配的休市通知 HTML 中抽取明确写出的安排。
	HolidayHTML Format = "holiday-html"
)

// File 定义一个自然月和一份来源资料。Month 为 YYYY-MM。
// 市场、场所、发布日期和公开版本标识由持有人从独立来源核对，不能用下载时间代替。
type File struct {
	Reader    io.Reader
	Format    Format
	Market    model.Market
	Venue     model.Venue
	Month     string
	Published model.Date
	Version   string
	// NoteField 可选，指定已核对的逐日文字说明字段，不参与开休市判断。
	NoteField string
}

// Row 保留一个来源状态与对应的自然日。一段明确的休市区间可以对应多条 Row。
// File 和原件 Number 从 1 开始。Raw 为原 JSON 对象或通知中的状态语句，不随 JSON 输出。
// ReadConfirmed 的派生日期没有原件行号或原始标志，Number 为 0，Flag 与 Raw 留空。
// 校验失败的记录可能缺少 Date 或 Status，应结合 Result.Issues 判断。
type Row struct {
	File, Number int
	Format       Format
	Date         model.Date
	Flag         string
	Status       calendar.Status
	Reason       string
	Published    model.Date
	Version      string
	Raw          string `json:"-"`
}

var (
	// ErrFormat 表示未知或不能安全解释的文件结构。
	ErrFormat = errors.New("unsupported SZSE calendar format")
	// ErrMonth 表示业务年月或文件间的月份边界有误。
	ErrMonth = errors.New("unexpected calendar month")
	// ErrFlag 表示未识别的交易标志。
	ErrFlag = errors.New("unknown trading flag")
	// ErrDuplicate 表示来源重复给出了同一日的相同安排。
	ErrDuplicate = errors.New("duplicate calendar date")
	// ErrIncomplete 表示文件外层明确不完整，或无法确认完整性。
	ErrIncomplete = errors.New("unconfirmed calendar envelope")
	// ErrLimit 表示输入超出文件或记录上限。
	ErrLimit = errors.New("calendar input limit exceeded")
)

// Location 定位文件序号、来源记录、字段与日期。零值表示没有对应行号或日期。
// First 是同日首次出现的记录号。错误消息不包含文件名、原文或未知标记。
type Location struct {
	File, Number, First int
	Date                model.Date
	Field               string
	cause               error
}

// Error 返回安全的定位说明。
func (e *Location) Error() string {
	return fmt.Sprintf("szse file=%d row=%d first=%d date=%s field=%s", e.File, e.Number, e.First, e.Date, e.Field)
}

// Unwrap 支持通过 errors.Is 区分缺日、冲突和未知标记等原因。
func (e *Location) Unwrap() error { return e.cause }

// Result 分别提供原始行和可用于查询的日历快照。即使返回错误也应检查 Issues。
type Result struct {
	Rows   []Row
	Issues []*Location
	// Headers 按文件序号保存 data 外的原始 JSON 字段或整月核对依据，索引从零开始。
	Headers  []map[string]string `json:"-"`
	snapshot *calendar.Calendar
}

// Calendar 返回导入完成时的日历副本。文件结构错误时为 nil。
// 日期冲突或未知时不选边，保留为缺口，具体原因见 Issues。
func (r Result) Calendar() *calendar.Calendar {
	if r.snapshot == nil {
		return nil
	}
	c := *r.snapshot
	return &c
}

// Register 把已经导入的日历注册到客户端。每次查询仍按客户端准入快照核对用途。
func (r Result) Register(c *guanchao.Client) error {
	if r.snapshot == nil {
		return model.ErrInvalidRequest
	}
	info := r.snapshot.Info()
	return guanchao.Register(c, calendar.Endpoint(), Source, model.MethodFile,
		[]guanchao.Scope{{Market: info.Market, Venue: info.Venue, Granularity: "day", Dates: &info.Dates}},
		builtin.Bind(Source, model.MethodFile, r.snapshot.FetchPage))
}

var publicVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

func (f File) validate() (model.DateRange, error) {
	if f.Market != model.MarketCN || f.Venue != model.VenueXSHE || (f.Format != MonthJSON && f.Format != HolidayHTML) {
		return model.DateRange{}, ErrFormat
	}
	if f.Reader == nil || f.Published.Validate() != nil || !publicVersion.MatchString(f.Version) {
		return model.DateRange{}, model.ErrInvalidRequest
	}
	if f.NoteField != "" && (f.Format != MonthJSON || f.NoteField == "jyrq" || f.NoteField == "jybz") {
		return model.DateRange{}, model.ErrInvalidRequest
	}
	start, err := time.Parse("2006-01", f.Month)
	if err != nil || start.Year() == 0 {
		return model.DateRange{}, ErrMonth
	}
	return model.DateRange{Start: model.Date(start.Format(time.DateOnly)), End: model.Date(start.AddDate(0, 1, -1).Format(time.DateOnly))}, nil
}

// Check 在打开本地原件前核对深交所日历文件的内置准入和用途。
func Check(use admission.Use) error {
	_, err := admission.Builtin().Check(admission.Path{Source: Source, Market: model.MarketCN, Venue: model.VenueXSHE,
		Mode: admission.File, Capability: "calendar.sessions", Granularity: "day"}, use)
	if err != nil {
		kind := model.ErrUnsupported
		if errors.Is(err, admission.ErrConditions) {
			kind = model.ErrUnauthorized
		}
		return model.NewError(kind, err)
	}
	return nil
}

// Read 顺序导入一个或多个相邻自然月，每月仅接受一份文件。准入在读流前完成。
// 完整月必须逐日有据。Partial 时可查询已确认日期，前后交易日查询不会跳过缺口。
func Read(ctx context.Context, use admission.Use, files ...File) (Result, error) {
	return read(ctx, use, files, nil)
}

func read(ctx context.Context, use admission.Use, files []File, checks []ConfirmedMonth) (Result, error) {
	if err := Check(use); err != nil {
		return Result{}, err
	}
	if len(files) == 0 {
		return Result{}, model.ErrInvalidRequest
	}
	info := calendar.Info{Market: model.MarketCN, Venue: model.VenueXSHE, Zone: Zone, Source: Source, Method: model.MethodFile, Origin: model.OriginRaw}
	ranges := make([]model.DateRange, len(files))
	for i, f := range files {
		dates, err := f.validate()
		if err == nil && checks != nil {
			err = checks[i].validate(dates)
		}
		if err == nil && i > 0 {
			next, _ := ranges[i-1].End.AddDays(1)
			if dates.Start != next {
				err = ErrMonth
			}
		}
		if err != nil {
			return Result{}, model.NewError(model.ErrInvalidRequest, &Location{File: i + 1, Field: "metadata", cause: err})
		}
		ranges[i] = dates
		if f.Format == HolidayHTML {
			info.Origin = model.OriginDerived
		}
	}
	info.Dates = model.DateRange{Start: ranges[0].Start, End: ranges[len(files)-1].End}
	result := Result{Headers: make([]map[string]string, len(files))}
	var days []calendar.Day
	for i, f := range files {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		first := len(result.Rows)
		if err := result.readFile(i+1, f, ranges[i]); err != nil {
			loc, ok := err.(*Location)
			if !ok {
				loc = &Location{File: i + 1, Field: "file", cause: err}
			}
			result.Issues = append(result.Issues, loc)
			return result, model.NewError(model.ErrParse, loc)
		}
		if checks != nil {
			if err := result.confirm(i+1, first, ranges[i], checks[i]); err != nil {
				result.Issues = append(result.Issues, err)
				return result, model.NewError(model.ErrData, err)
			}
		}
		days = append(days, result.collect(i+1, first, ranges[i])...)
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	snapshot, err := calendar.New(info, days)
	if err != nil {
		return result, err
	}
	result.snapshot = snapshot
	var causes []error
	if len(result.Issues) > 0 && len(days) > 0 {
		causes = append(causes, model.ErrPartial)
	}
	for _, loc := range result.Issues {
		kind := model.ErrData
		if errors.Is(loc, calendar.ErrGap) {
			kind = model.ErrNotCovered
		}
		causes = append(causes, model.NewError(kind, loc))
	}
	return result, errors.Join(causes...)
}

func (r *Result) readFile(index int, f File, dates model.DateRange) error {
	b, err := io.ReadAll(io.LimitReader(f.Reader, maxFile+1))
	if err != nil {
		return err
	}
	if len(b) > maxFile {
		return ErrLimit
	}
	b = bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf})
	if !utf8.Valid(b) {
		return ErrFormat
	}
	start := len(r.Rows)
	if f.Format == MonthJSON {
		err = r.month(index, b, dates, f.NoteField)
	} else {
		err = r.notice(index, b, dates, f.Published)
	}
	for i := start; i < len(r.Rows); i++ {
		r.Rows[i].Format = f.Format
		r.Rows[i].Published = f.Published
		r.Rows[i].Version = f.Version
	}
	return err
}

// 先按日期消除歧义，再构建 Calendar。未知标志不能被同日的另一行掩盖。
func (r *Result) collect(file, first int, dates model.DateRange) []calendar.Day {
	seen := make(map[model.Date]Row)
	blocked := make(map[model.Date]bool)
	for _, row := range r.Rows[first:] {
		if !dates.Contains(row.Date) {
			continue
		}
		if row.Status == "" {
			blocked[row.Date] = true
		}
		if prev, ok := seen[row.Date]; ok {
			cause := ErrDuplicate
			if prev.Status != row.Status || prev.Flag != row.Flag || prev.Reason != row.Reason {
				cause = calendar.ErrConflict
				blocked[row.Date] = true
			}
			r.Issues = append(r.Issues, &Location{File: file, Number: row.Number, First: prev.Number, Date: row.Date, Field: "duplicate", cause: cause})
			continue
		}
		seen[row.Date] = row
	}
	var days []calendar.Day
	for d := dates.Start; ; d, _ = d.AddDays(1) {
		row, ok := seen[d]
		if !ok {
			r.Issues = append(r.Issues, &Location{File: file, Date: d, Field: "missing", cause: calendar.ErrGap})
		} else if !blocked[d] {
			days = append(days, calendar.Day{Date: d, Status: row.Status, Version: row.Version, Reason: row.Reason,
				Published: model.Publication{Day: row.Published, Zone: Zone}})
		}
		if d == dates.End {
			break
		}
	}
	return days
}
