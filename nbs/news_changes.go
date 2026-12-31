package nbs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// NewsCheckpoint 记录最近一次订阅中已消费的编号、日期与属性摘要。
// 零值从头消费。仅用于本人可信的私有存储，默认 JSON 不含消费位置。
type NewsCheckpoint struct{ pos newsPosition }

type newsPosition struct {
	Version   string
	Collected time.Time
	First     model.Date `json:",omitzero"`
	Pending   string
	Seen      map[string]newsStamp
}

type newsStamp struct {
	Day    model.Date
	Digest string
}

const newsVersion = "nbs-rss/news/v1"

// String 不展开消费位置。
func (NewsCheckpoint) String() string { return "nbs.NewsCheckpoint" }

// GoString 隐藏调试输出中的消费位置。
func (p NewsCheckpoint) GoString() string { return p.String() }

func newsCursorError() error { return model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor) }

// MarshalBinary 导出本地续点。校验和只用于检测意外损坏，不能验证用户身份。
func (p NewsCheckpoint) MarshalBinary() ([]byte, error) {
	if p.pos.Version != newsVersion {
		return nil, newsCursorError()
	}
	b, err := json.Marshal(p.pos)
	if err != nil {
		return nil, newsCursorError()
	}
	sum := sha256.Sum256(b)
	return append(sum[:], b...), nil
}

// ParseNewsCheckpoint 从本地可信存储恢复由 MarshalBinary 导出的消费位置。
func ParseNewsCheckpoint(b []byte) (NewsCheckpoint, error) {
	if len(b) <= sha256.Size {
		return NewsCheckpoint{}, newsCursorError()
	}
	data := b[sha256.Size:]
	sum := sha256.Sum256(data)
	var p newsPosition
	if !bytes.Equal(sum[:], b[:sha256.Size]) || json.Unmarshal(data, &p) != nil ||
		p.Version != newsVersion || p.Collected.IsZero() || p.Seen == nil {
		return NewsCheckpoint{}, newsCursorError()
	}
	return NewsCheckpoint{pos: p}, nil
}

// NewsPage 是一次本地增量对账的结果。成功处理本页后才可保存候选续点。
// More 为真须继续使用同一份完整订阅，不要为翻页重复发出 HTTP 请求。
type NewsPage struct {
	Result     model.Result[Bulletin]
	Checkpoint NewsCheckpoint
	More       bool
}

// NewsChanges 从 NewsEndpoint 的原始完整结果中取最多 limit 条新增发布。
// 同一编号异文、未取完时更换快照、窗口无交叠或中间缺项均保留旧续点。
// 跨窗口只允许早于新窗口首日的已读项自然滚出，不据此判定撤回。
func NewsChanges(ctx context.Context, r model.Result[Bulletin], after NewsCheckpoint, limit int) (NewsPage, error) {
	failed := NewsPage{Checkpoint: after}
	if err := ctx.Err(); err != nil {
		return failed, err
	}
	if limit < 1 {
		return failed, model.ErrInvalidRequest
	}
	if err := r.Err(); err != nil {
		return failed, err
	}
	if r.Meta.Source != Source || r.Meta.Method != model.MethodOnline || r.Meta.Collected == nil {
		return failed, model.ErrInvalidResult
	}
	old := after.pos
	collected := r.Meta.Collected.Time()
	if old.Pending != "" && !collected.Equal(old.Collected) {
		return failed, model.NewError(model.ErrProtocol, guanchao.ErrSnapshotChanged)
	}
	if collected.Before(old.Collected) {
		return failed, newsCursorError()
	}
	next := newsPosition{Version: newsVersion, Collected: collected, Seen: make(map[string]newsStamp, len(r.Records))}
	snapshot := sha256.New()
	var added []model.Record[Bulletin]
	more := false
	for i, row := range r.Records {
		if err := ctx.Err(); err != nil {
			return failed, err
		}
		v := row.Value
		if v.ID == "" || i > 0 && compareFeed(r.Records[i-1].Value, v) >= 0 {
			return failed, model.ErrInvalidResult
		}
		b, err := json.Marshal(v)
		if err != nil {
			return failed, model.ErrInvalidResult
		}
		sum := sha256.Sum256(b)
		snapshot.Write(sum[:])
		stamp := newsStamp{Day: v.Published.Day, Digest: hex.EncodeToString(sum[:])}
		if prev, ok := old.Seen[v.ID]; ok {
			if prev != stamp {
				return failed, model.NewError(model.ErrData, guanchao.ErrKeyConflict)
			}
		} else if len(added) < limit {
			added = append(added, row)
		} else {
			more = true
			continue
		}
		next.Seen[v.ID] = stamp
	}
	current := hex.EncodeToString(snapshot.Sum(nil))
	if old.Pending != "" && old.Pending != current {
		return failed, model.NewError(model.ErrProtocol, guanchao.ErrSnapshotChanged)
	}
	if more {
		next.Pending = current
	}
	if len(r.Records) > 0 {
		next.First = r.Records[0].Value.Published.Day
	}
	if !overlaps(old, next) {
		return failed, model.NewError(model.ErrNotCovered, guanchao.ErrTruncated)
	}
	r.Records = added
	return NewsPage{Result: r, Checkpoint: NewsCheckpoint{pos: next}, More: more}, nil
}

func overlaps(old, next newsPosition) bool {
	if len(old.Seen) == 0 {
		return true
	}
	if next.First < old.First {
		return false
	}
	shared := false
	for id, s := range old.Seen {
		if s.Day < next.First {
			continue
		}
		if _, ok := next.Seen[id]; !ok {
			return false
		}
		shared = true
	}
	return shared
}
