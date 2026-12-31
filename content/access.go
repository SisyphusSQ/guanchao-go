package content

import (
	"context"
	"errors"
	"io"
	"math"
	"sync"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Kind 限制本次申请的原件类型，目录、附件和文字稿须独立核权。
type Kind string

const (
	PDF        Kind = "pdf"        // PDF 原件，例如公告附件或研报。
	Transcript Kind = "transcript" // UTF-8 纯文字稿。
)

var (
	// ErrTooLarge 表示读取的内容超过上限。
	ErrTooLarge = errors.New("content exceeds size limit")
	// ErrInterrupted 表示原始读取中断、长度不符或服务器只返回了部分内容。
	ErrInterrupted = errors.New("incomplete content")
	// ErrMediaType 表示实际内容或响应类型不符合约定。
	ErrMediaType = errors.New("unexpected content type")
	// ErrHTML 表示返回了网页，可能为登录页。不能单凭 HTML 认定账号拒权。
	ErrHTML = errors.New("received HTML page")
	// ErrInvalidPDF 表示未通过 PDF 文件结构核对。
	ErrInvalidPDF = errors.New("invalid PDF structure")
	// ErrRedirect 表示直取目标要求跳转，SDK 未跟随。
	ErrRedirect = errors.New("redirect blocked")
	// ErrUnavailable 表示公开入口缺失或服务端报告原件不存在。
	ErrUnavailable = errors.New("resource unavailable")
)

// Resource 只描述已获准使用的索引身份与本次用户选择，不包含直取地址或凭据。
// Part 标识该版本的具体附件或文字稿。多份原件须分别标识，不能只用标题定位。
// AsOf 非零时检查截至该时刻能否确认此版已公开。ExpectedBytes 为零表示未知。
type Resource struct {
	Origin        Origin
	Market        model.Market
	Kind          Kind
	Part          string
	AsOf          time.Time
	ExpectedBytes int64
}

// Validate 核对身份、种类、附件标识、长度和可知时刻。
// 不发起读取，也不证明账号具有原件访问权。
func (r Resource) Validate() error {
	if (r.Kind != PDF && r.Kind != Transcript) || (model.Coverage{Market: r.Market}).Validate() != nil ||
		!identifier(r.Part) || r.ExpectedBytes < 0 || r.Origin.Validate() != nil {
		return model.ErrInvalidRequest
	}
	if !r.AsOf.IsZero() {
		if ok, err := r.Origin.VisibleAt(r.AsOf); !ok {
			return model.NewError(model.ErrNotCovered, err)
		}
	}
	return nil
}

// Link 只返回索引中已有的获准永久入口，不访问网络或索取凭据。
func (r Resource) Link() (string, error) {
	if err := r.Validate(); err != nil {
		return "", err
	}
	if r.Origin.URL == "" {
		return "", model.NewError(model.ErrNotCovered, ErrUnavailable)
	}
	return r.Origin.URL, nil
}

// OpenFile 接管并关闭调用方明确提供的获权文件，包括失败路径。limit 是正数字节上限。
// file.Close 须允许与 Read 并发并能解除阻塞。校验成功后调用方负责关闭返回的内存流。
func OpenFile(ctx context.Context, r Resource, file io.ReadCloser, limit int64) (io.ReadCloser, error) {
	if file == nil {
		return nil, model.ErrInvalidRequest
	}
	closeInput := sync.OnceValue(file.Close)
	defer closeInput()
	if limit < 1 || limit == math.MaxInt64 {
		return nil, model.ErrInvalidRequest
	}
	if err := r.Validate(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { closeInput() })
	data, readErr := io.ReadAll(io.LimitReader(file, limit+1))
	stop()
	closeErr := closeInput()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, model.NewError(model.ErrData, ErrTooLarge)
	}
	if readErr != nil || closeErr != nil {
		// 不把文件名、系统错误和读取片段带出。
		return nil, model.NewError(model.ErrTransport, ErrInterrupted)
	}
	if err := r.check(data, "", false); err != nil {
		return nil, err
	}
	return newStream(ctx, data)
}

// stream 仅在文件与传输均已关闭、整份内容通过核验后交给调用方。
type stream struct {
	mu   sync.Mutex
	ctx  context.Context
	data []byte
	pos  int
}

func newStream(ctx context.Context, data []byte) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &stream{ctx: ctx, data: data}, nil
}

func (*stream) String() string     { return "content.stream" }
func (s *stream) GoString() string { return s.String() }

func (s *stream) Read(buf []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data == nil {
		return 0, io.ErrClosedPipe
	}
	if err := s.ctx.Err(); err != nil {
		return 0, err
	}
	if s.pos == len(s.data) {
		return 0, io.EOF
	}
	n := copy(buf, s.data[s.pos:])
	s.pos += n
	return n, nil
}

func (s *stream) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.data)
	s.data, s.ctx = nil, nil
	return nil
}
