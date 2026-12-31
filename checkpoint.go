package guanchao

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Progress 表示调用方已确认消费的范围。只在窗口结束时推进 Confirmed。
// 尚未取完的窗口整个保留在 Remaining 中，避免由乱序记录猜测已覆盖的日期。
type Progress struct {
	Source    string
	Method    model.Method
	Pages     int
	Records   int
	Done      bool
	Confirmed *model.Coverage
	Remaining *model.Coverage
}

// Checkpoint 是同一来源、查询条件和分页规则下的消费位置。零值从头开始。
// 常规 JSON 不含续点。需要持久化时由应用显式调用 MarshalBinary。
type Checkpoint struct {
	pos     position
	history *pageHistory
}

type position struct {
	Binding               string
	Source                string
	Method                model.Method
	Coverage              model.Coverage
	Start                 model.Date `json:",omitempty"`
	Cursor                []byte
	Snapshot              string
	WindowQuery           string
	Pages, Records        int
	Window, WindowRecords int
	Total                 *int
	Done                  bool
}

// 每次确认只追加本页摘要。此前交给调用方的续点不会因继续取页而改变。
type pageHistory struct {
	previous *pageHistory
	page     pageDigest
}

type pageDigest struct {
	Window    int
	Cursor    string
	Signature string
	Keys      map[string]string
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// Progress 返回公开进度的独立副本。
func (c Checkpoint) Progress() Progress {
	p := c.pos
	out := Progress{Source: p.Source, Method: p.Method, Pages: p.Pages, Records: p.Records, Done: p.Done}
	if p.Binding == "" {
		return out
	}
	scope := Scope{Market: p.Coverage.Market, Dates: p.Coverage.Dates, Times: p.Coverage.Times}
	full := scope.clone().coverage()
	if p.Done {
		out.Confirmed = &full
		return out
	}
	out.Remaining = &full
	if dates := full.Dates; dates != nil && p.Start > dates.Start {
		end, _ := p.Start.AddDays(-1)
		out.Confirmed = &model.Coverage{Market: full.Market, Dates: &model.DateRange{Start: dates.Start, End: end}}
		dates.Start = p.Start
	}
	return out
}

// String 仅输出确认的页数、去重后记录数与完成标记。
func (c Checkpoint) String() string {
	return fmt.Sprintf("checkpoint(pages=%d, records=%d, done=%t)", c.pos.Pages, c.pos.Records, c.pos.Done)
}

// GoString 防止 %#v 展开续点。
func (c Checkpoint) GoString() string { return c.String() }

type storedCheckpoint struct {
	Position position
	Pages    []pageDigest
}

// MarshalBinary 导出私有续点。校验和仅识别意外损坏，内容未经加密，须按凭据保管。
func (c Checkpoint) MarshalBinary() ([]byte, error) {
	if c.pos.Binding == "" {
		return nil, model.NewError(model.ErrInvalidRequest, ErrCursor)
	}
	wire := storedCheckpoint{Position: c.pos}
	for h := c.history; h != nil; h = h.previous {
		wire.Pages = append(wire.Pages, h.page)
	}
	data, err := json.Marshal(wire)
	if err != nil {
		return nil, model.NewError(model.ErrInvalidRequest, ErrCursor)
	}
	sum := sha256.Sum256(data)
	return append(sum[:], data...), nil
}

// UnmarshalBinary 恢复应用自己保存的续点。请求条件在 Stream 开始前再次核对。
func (c *Checkpoint) UnmarshalBinary(data []byte) error {
	invalid := model.NewError(model.ErrInvalidRequest, ErrCursor)
	if len(data) <= sha256.Size {
		return invalid
	}
	payload := data[sha256.Size:]
	sum := sha256.Sum256(payload)
	var wire storedCheckpoint
	if !bytes.Equal(data[:sha256.Size], sum[:]) || json.Unmarshal(payload, &wire) != nil {
		return invalid
	}
	p := wire.Position
	if p.Binding == "" || p.Coverage.Validate() != nil || p.Pages < 0 || p.Records < 0 ||
		(!p.Done && p.Pages != len(wire.Pages)) || p.Coverage.Dates != nil && !p.Coverage.Dates.Contains(p.Start) {
		return invalid
	}
	next := Checkpoint{pos: p}
	for i := len(wire.Pages) - 1; i >= 0; i-- {
		next.history = &pageHistory{previous: next.history, page: wire.Pages[i]}
	}
	*c = next
	return nil
}
