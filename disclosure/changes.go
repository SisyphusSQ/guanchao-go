package disclosure

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// Change 是一只证券在一个原始渠道上的独立公告版本。
// 同一签发版本在其他渠道稍后出现时会另行交付，不覆盖已读出处。
type Change struct {
	Security security.ID
	Record
}

// Key 标识稳定证券与渠道版本。键可能含非公开编号，不要写日志。
func (c Change) Key() string {
	key, _ := json.Marshal([]any{c.Security, c.Origin.ID})
	return string(key)
}

// Checkpoint 是针对固定来源、起日与筛选条件的本地消费位置。零值从头读取。
// 只保存条件与版本摘要以及日期、可知截止点，不含标题、链接或原始业务键。
type Checkpoint struct{ pos position }

type position struct {
	Binding string
	End     model.Date
	AsOf    time.Time
	Pending string
	Seen    map[string]string
}

// String 不展开私有续点。
func (Checkpoint) String() string { return "disclosure.Checkpoint" }

// GoString 对调试格式同样隐藏消费位置。
func (c Checkpoint) GoString() string { return c.String() }

func cursorError() error { return model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor) }

// MarshalBinary 持久化候选续点。校验和用于检测意外损坏，不提供身份认证。
func (c Checkpoint) MarshalBinary() ([]byte, error) {
	if c.pos.Binding == "" {
		return nil, cursorError()
	}
	b, err := json.Marshal(c.pos)
	if err != nil {
		return nil, cursorError()
	}
	sum := sha256.Sum256(b)
	return append(sum[:], b...), nil
}

// ParseCheckpoint 只恢复应用从自身可信存储读回的续点。
func ParseCheckpoint(raw []byte) (Checkpoint, error) {
	if len(raw) <= sha256.Size {
		return Checkpoint{}, cursorError()
	}
	b := raw[sha256.Size:]
	sum := sha256.Sum256(b)
	var p position
	if !bytes.Equal(sum[:], raw[:sha256.Size]) || json.Unmarshal(b, &p) != nil || p.Binding == "" || p.End == "" || p.AsOf.IsZero() || p.Seen == nil {
		return Checkpoint{}, cursorError()
	}
	return Checkpoint{pos: p}, nil
}

// ChangePage 按发布时间、渠道版本与证券稳定交付一页。成功处理后才保存 Checkpoint。
// More 为真时继续使用同一档案、时点、目录映射和筛选条件。
type ChangePage struct {
	Result     model.Result[Change]
	Checkpoint Checkpoint
	More       bool
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Changes 只消费精确发布时间、证券身份和整段覆盖均已核实的获权公告目录。
// 一份完整快照读完后可向后延长 Dates.End、推进 AsOf，旧版本必须仍可核对。
// 后到条目按原始身份识别，不依赖最新一条时间戳。遇缺口不交付新页或推进续点，
// 调用方仍可通过 Notices 查看可用的日期级原报及失败范围。
func (idx *Index) Changes(ctx context.Context, q Query, after Checkpoint) (ChangePage, error) {
	failed := ChangePage{Checkpoint: after}
	if !q.valid() {
		return failed, model.ErrInvalidRequest
	}
	key, err := json.Marshal([]any{"notice-v1", idx.source, q.Dates.Start, q.Venue, q.Security, q.Category, q.Event, q.Source, q.Version, q.Reference, q.Parent})
	if err != nil {
		return failed, model.ErrInvalidRequest
	}
	old := after.pos
	if old.Binding == "" {
		old.Binding = digest(key)
		old.Seen = map[string]string{}
	} else if old.Binding != digest(key) || q.Dates.End < old.End || q.AsOf.Before(old.AsOf) {
		return failed, cursorError()
	}
	if old.Pending != "" && (q.Dates.End != old.End || !q.AsOf.Equal(old.AsOf)) {
		return failed, model.NewError(model.ErrProtocol, guanchao.ErrSnapshotChanged)
	}
	source, err := idx.Notices(ctx, q)
	if err != nil {
		failed.Result = model.Result[Change]{Meta: source.Meta, Completeness: source.Completeness, Failures: source.Failures}
		return failed, err
	}
	failed.Result.Meta = source.Meta
	var rows []Change
	for _, item := range source.Records {
		for _, r := range item.Value.Sources {
			if r.Origin.Published.At == nil {
				failed.Result.Failures = append(failed.Result.Failures, model.Failure{
					Instrument: &r.Instrument, Object: "published",
					Coverage: model.Coverage{Market: r.Instrument.Market, Dates: &model.DateRange{Start: r.Day, End: r.Day}},
					Err:      model.NewError(model.ErrNotCovered, model.ErrTimeUncertain),
				})
				continue
			}
			rows = append(rows, Change{Security: item.Value.Security, Record: r})
		}
	}
	if len(failed.Result.Failures) > 0 {
		failed.Result.Completeness = model.Failed
		return failed, failed.Result.Err()
	}
	slices.SortFunc(rows, func(a, b Change) int {
		if d := a.Origin.Published.At.Time().Compare(b.Origin.Published.At.Time()); d != 0 {
			return d
		}
		return strings.Compare(a.Key(), b.Key())
	})
	out := model.Result[Change]{Meta: source.Meta, Completeness: model.Complete}
	next := position{Binding: old.Binding, End: q.Dates.End, AsOf: q.AsOf, Seen: maps.Clone(old.Seen)}
	snapshot := sha256.New()
	snapshot.Write([]byte(idx.snapshot))
	// 换码前后可能复用同一渠道编号。先核对整份快照，连尚未交付的页也不能发生身份冲突。
	seen := make(map[string]struct{}, len(rows))
	matched := 0
	more := false
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return failed, err
		}
		key := digest([]byte(row.Key()))
		if _, duplicate := seen[key]; duplicate {
			return failed, model.NewError(model.ErrData, guanchao.ErrKeyConflict)
		}
		seen[key] = struct{}{}
		data, err := json.Marshal(row)
		if err != nil {
			return failed, model.NewError(model.ErrData, err)
		}
		fingerprint := digest(data)
		snapshot.Write([]byte(fingerprint))
		if prior, ok := old.Seen[key]; ok {
			if prior != fingerprint {
				return failed, model.NewError(model.ErrData, guanchao.ErrKeyConflict)
			}
			matched++
			continue
		}
		if q.PageSize > 0 && len(out.Records) >= q.PageSize {
			more = true
			continue
		}
		out.Records = append(out.Records, model.Record[Change]{Value: row})
		next.Seen[key] = fingerprint
	}
	current := hex.EncodeToString(snapshot.Sum(nil))
	if matched != len(old.Seen) || old.Pending != "" && old.Pending != current {
		return failed, model.NewError(model.ErrProtocol, guanchao.ErrSnapshotChanged)
	}
	if more {
		next.Pending = current
	}
	return ChangePage{Result: out, Checkpoint: Checkpoint{pos: next}, More: more}, nil
}
