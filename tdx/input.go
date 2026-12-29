// Package tdx 只读调用方指定的盘后日线文件。内置 s23 路径待核时拒绝读取。
package tdx

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/admission"
	"github.com/SisyphusSQ/guanchao-go/model"
)

// Source 是盘后文件的内置来源标识。
const Source = "s23"

// Format 区分裸文件和压缩包，不按字节猜测容器格式。
type Format string

const (
	// Day 为单个 .day 文件。
	Day Format = "day"
	// ZIP 为包含各场所 lday 目录的盘后包。
	ZIP Format = "zip"
)

// Layout 必须与实际版本、价格口径、单位和定稿状态逐一核对。
type Layout string

// AShareDay32LE 仅适用于已确认的 A 股盘后未复权定稿记录。
// 每条 32 字节小端，价格为人民币分，成交量为股，成交额为 binary32 人民币元。
const AShareDay32LE Layout = "a-share-day32le-cent-share-yuan-final"

// Member 对应一个显式选择的标的。Name 为原裸文件名或 ZIP 内完整相对路径。
// Dates 必须来自独立核对的文件覆盖说明，不能按第一条和最后一条推断。
type Member struct {
	ID    model.InstrumentID
	Name  string
	Dates model.DateRange
}

// Input 描述同一版本和布局的只读输入。Reader 和字节数 Size 必须在使用期间保持不变。
// Version 是已核实的公开文件版本标识。Use 是调用方核对的文件用途，不能提升权限。
type Input struct {
	Reader  io.ReaderAt
	Size    int64
	Format  Format
	Layout  Layout
	Version string
	Members []Member
	Use     admission.Use
}

var (
	// ErrLayout 表示文件版本、布局或容器不受支持。
	ErrLayout = errors.New("unsupported daily file layout")
	// ErrMember 表示成员名、场所或目录与指定证券不符，或存在重名。
	ErrMember = errors.New("ambiguous or mismatched daily file member")
	// ErrEmpty 表示空文件或无可识别日线目录的空包。
	ErrEmpty = errors.New("empty daily input")
	// ErrLimit 表示超出文件、成员或目录资源上限。
	ErrLimit = errors.New("daily file size limit exceeded")
)

// Location 在进程内定位失败，Member 为 Input.Members 的从 1 开始的序号。
// Record 为从 1 开始的记录号，Offset 为记录开头相对于解压后成员的字节偏移。
// 非记录错误的 Record 为 0，Offset 为 -1。Field 为公开字段名。
// Raw 仅在存在完整的坏记录时提供，不应随日志外发。
type Location struct {
	Member, Record int
	Offset         int64
	Field          string
	Raw            *Raw `json:"-"`
	cause          error
}

// Error 不显示路径、代码、来源数据和底层错误文本。
func (e *Location) Error() string {
	return fmt.Sprintf("tdx member=%d record=%d offset=%d field=%s", e.Member, e.Record, e.Offset, e.Field)
}

// GoString 不展开原始记录。
func (e *Location) GoString() string { return e.Error() }

// Unwrap 让 errors.Is 和 errors.As 识别底层原因。
func (e *Location) Unwrap() error { return e.cause }

func located(index int, field string, kind model.ErrorKind, cause error) *model.QueryError {
	return model.NewError(kind, &Location{Member: index, Field: field, Offset: -1, cause: cause})
}

var (
	publicVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	digits        = regexp.MustCompile(`^[0-9]{6}$`)
)

// 仅核对声明是否落在支持的代码段。证券身份、上市期和历史别名仍需另证。
func prefix(id model.InstrumentID) string {
	if id.Market != model.MarketCN || id.Asset != model.AssetStock || !digits.MatchString(id.Code) {
		return ""
	}
	c := id.Code
	switch id.Venue {
	case model.VenueXSHG:
		switch c[:3] {
		case "600", "601", "603", "605", "688":
			return "sh"
		}
	case model.VenueXSHE:
		if ("000001" <= c && c <= "000999") || ("001200" <= c && c <= "004999") ||
			(c >= "300001" && c <= "301999") {
			return "sz"
		}
	case model.VenueBJSE:
		if strings.HasPrefix(c, "920") {
			return "bj"
		}
	}
	return ""
}

func (in Input) validate() error {
	if in.Reader == nil || in.Size < 0 || len(in.Members) == 0 {
		return model.ErrInvalidRequest
	}
	if (in.Format != Day && in.Format != ZIP) || in.Layout != AShareDay32LE || !publicVersion.MatchString(in.Version) {
		return located(0, "layout", model.ErrUnsupported, ErrLayout)
	}
	if in.Format == Day && len(in.Members) != 1 {
		return located(0, "member", model.ErrInvalidRequest, ErrMember)
	}
	seen := make(map[model.InstrumentID]bool)
	for i, m := range in.Members {
		venue := prefix(m.ID)
		if venue == "" || seen[m.ID] {
			return located(i+1, "id", model.ErrInvalidRequest, ErrMember)
		}
		seen[m.ID] = true
		if err := m.Dates.Validate(); err != nil {
			return located(i+1, "coverage", model.ErrInvalidRequest, err)
		}
		name := venue + m.ID.Code + ".day"
		if in.Format == ZIP {
			name = venue + "/lday/" + name
		}
		if m.Name != name && (in.Format != ZIP || m.Name != "vipdoc/"+name) {
			return located(i+1, "name", model.ErrInvalidRequest, ErrMember)
		}
	}
	return nil
}
