package news

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Checkpoint 是跨快照的消费位置，零值从头读取。默认 JSON 不含续点内容。
// 只保存条件摘要、边界和已消费版本摘要，不含标题、链接或正文。
type Checkpoint struct {
	state position
}

type position struct {
	Binding string
	End     time.Time
	AsOf    time.Time
	Pending string
	Seen    map[string]string
}

// String 不展开续点。
func (Checkpoint) String() string { return "news.Checkpoint" }

// GoString 对调试格式同样隐藏续点。
func (c Checkpoint) GoString() string { return c.String() }

func cursorError() error { return model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor) }

// MarshalBinary 导出应用私有的续点。校验和仅用于发现意外损坏。
func (c Checkpoint) MarshalBinary() ([]byte, error) {
	if c.state.Binding == "" {
		return nil, cursorError()
	}
	data, err := json.Marshal(c.state)
	if err != nil {
		return nil, cursorError()
	}
	sum := sha256.Sum256(data)
	return append(sum[:], data...), nil
}

// ParseCheckpoint 恢复由 MarshalBinary 保存的本地续点。不要接收不可信来源的续点。
func ParseCheckpoint(raw []byte) (Checkpoint, error) {
	if len(raw) <= sha256.Size {
		return Checkpoint{}, cursorError()
	}
	data := raw[sha256.Size:]
	sum := sha256.Sum256(data)
	var s position
	if !bytes.Equal(raw[:sha256.Size], sum[:]) || json.Unmarshal(data, &s) != nil ||
		s.Binding == "" || s.Seen == nil || s.AsOf.IsZero() || s.End.IsZero() {
		return Checkpoint{}, cursorError()
	}
	return Checkpoint{state: s}, nil
}

// ChangePage 返回新增的独立版本和候选续点。业务落库成功后才保存 Checkpoint。
// More 为真须继续使用本次快照，取完后才可换到下一份完整快照。
type ChangePage struct {
	Result     model.Result[Item]
	Checkpoint Checkpoint
	More       bool
}

// Changes 在相同频道和起点下逐页对账。取完一份快照后可延长结束时间或推进 AsOf。
// 旧版须继续存在，更正和撤回应作为独立版本追加。来源缺页或冲突时保留原续点。
func (idx *Index) Changes(ctx context.Context, q Query, after Checkpoint) (ChangePage, error) {
	page := ChangePage{Checkpoint: after}
	fields := []any{"news-v1", idx.source, q.Feed, q.Times.Start.UTC(), q.Security, q.BroadcastDates}
	if q.Feed.Kind == Policy {
		fields = append(fields, q.PolicyFilter)
	}
	binding, err := json.Marshal(fields)
	if err != nil || !q.valid() {
		return page, model.ErrInvalidRequest
	}
	pos := after.state
	if pos.Binding == "" {
		pos.Binding = digest(binding)
		pos.Seen = map[string]string{}
	} else if pos.Binding != digest(binding) || q.Times.End.Before(pos.End) || q.AsOf.Before(pos.AsOf) {
		return page, cursorError()
	}
	if pos.Pending != "" && (!q.Times.End.Equal(pos.End) || !q.AsOf.Equal(pos.AsOf)) {
		return page, model.NewError(model.ErrProtocol, guanchao.ErrSnapshotChanged)
	}
	r, err := idx.Lookup(ctx, q)
	if err != nil {
		// 失败快照不能提交新版本。仅保留范围诊断，原始可用行可通过 Lookup 单独读取。
		r.Records = nil
		page.Result = r
		return page, err
	}
	next := position{Binding: pos.Binding, End: q.Times.End, AsOf: q.AsOf, Seen: maps.Clone(pos.Seen)}
	var added []model.Record[Item]
	matched := 0
	// 同一次翻页还须绑定未消费条目的实际证券映射，避免换目录后遗漏尾页。
	snapshot := sha256.New()
	snapshot.Write([]byte(idx.snapshot))
	more := false
	for _, row := range r.Records {
		if err := ctx.Err(); err != nil {
			return page, err
		}
		key := digest([]byte(row.Value.Key()))
		data, err := json.Marshal(row.Value)
		if err != nil {
			return page, model.NewError(model.ErrData, err)
		}
		fingerprint := digest(data)
		snapshot.Write([]byte(fingerprint))
		if old, ok := pos.Seen[key]; ok {
			if old != fingerprint {
				return page, model.NewError(model.ErrData, guanchao.ErrKeyConflict)
			}
			matched++
			continue
		}
		if q.PageSize > 0 && len(added) >= q.PageSize {
			more = true
			continue
		}
		added = append(added, row)
		next.Seen[key] = fingerprint
	}
	current := hex.EncodeToString(snapshot.Sum(nil))
	if more {
		next.Pending = current
	}
	if matched != len(pos.Seen) || pos.Pending != "" && pos.Pending != current {
		return page, model.NewError(model.ErrProtocol, guanchao.ErrSnapshotChanged)
	}
	r.Records = added
	return ChangePage{Result: r, Checkpoint: Checkpoint{state: next}, More: next.Pending != ""}, nil
}
