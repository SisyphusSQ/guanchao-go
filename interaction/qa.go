package interaction

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

// Access 仅描述本版本问答文字的本地读取条件。
type Access string

const (
	Metadata   Access = "metadata"   // 仅有获准的元数据。
	Missing    Access = "missing"    // 文字缺失，原因未知。
	Restricted Access = "restricted" // 文字明确受限。
	Provided   Access = "provided"   // 用户另行确认可读且实际提供文字。
)

// Version 是一条问题或答复的一个版本。Previous 指向紧邻的上一个版本。
type Version struct {
	Origin   content.Origin
	Previous content.ID
	Access   Access
	Text     string `json:",omitempty"`
	// Withdrawn 仅在有来源编号、明确上版和原始撤回依据时填写。本次撤回不携带正文。
	Withdrawn bool `json:",omitempty"`
}

// String 不把文字、原始标识或链接写入常规诊断。
func (Version) String() string { return "interaction.Version" }

// GoString 使调试格式也只显示类型。
func (v Version) GoString() string { return v.String() }

// Message 表示单个提问或单次答复。Sent 是发生时间，不替代各版本的可知时间。
// 答复的 ReplyTo 指向它所回应的问题版本，不按相邻行、提问人或正文推断。
type Message struct {
	Sent     model.Publication
	ReplyTo  content.ID
	Versions []Version
}

// Withdrawn 判断当前可见序列的最后一版是否为明确撤回。历史版本仍可回查。
func (m Message) Withdrawn() bool {
	return len(m.Versions) > 0 && m.Versions[len(m.Versions)-1].Withdrawn
}

// Question 按渠道记录单个问题及答复范围。每个回复独立保留其版本序列。
type Question struct {
	Instrument  model.InstrumentID
	Company     string
	Day         model.Date
	Ask         Message
	ReplyStatus Status
	Replies     []Message
}

func (q Question) key() string {
	b, _ := json.Marshal([]any{q.Instrument, q.Ask.Versions[0].Origin.ID})
	return string(b)
}

// AnswerState 描述截至查询时点的可证明状态。
type AnswerState string

const (
	Answered          AnswerState = "answered"           // 至少一次可见答复未见撤回，未必取得所有答复。
	Unanswered        AnswerState = "unanswered"         // 已确认答复范围完整，尚未见答复。
	Unknown           AnswerState = "unknown"            // 证据不足，不能认定尚未答复。
	QuestionWithdrawn AnswerState = "question_withdrawn" // 提问已明确撤回。
	RepliesWithdrawn  AnswerState = "replies_withdrawn"  // 已见的答复均有明确撤回版本。
)

// Thread 只保留查询时点可见的问题、答复及其修订。
type Thread struct {
	Question
	Security security.ID
	State    AnswerState
}

// Key 是供分页消费的稳定问题键，不随追加答复变化。
func (t Thread) Key() string { return t.key() }

func (q Question) validate(a *Archive, text bool) error {
	if !a.matches(q.Instrument, q.Company, q.Day) || !q.ReplyStatus.valid() || q.Ask.ReplyTo != (content.ID{}) || q.ReplyStatus == Complete && q.Replies == nil {
		return model.ErrData
	}
	if q.ReplyStatus == Denied && len(q.Replies) > 0 {
		return model.ErrUnauthorized
	}
	sent := q.Ask.Sent
	if sent == (model.Publication{}) {
		// 只有提问日时，仍然可以排除前一天发出的答复，不据此补写发生时刻。
		sent = model.Publication{Day: q.Day, Zone: "Asia/Shanghai"}
	} else {
		days, err := sent.DatesIn("Asia/Shanghai")
		if err != nil || !days.Contains(q.Day) {
			return model.ErrData
		}
	}
	asked := make(map[content.ID]model.Publication)
	if err := q.Ask.validate(a.Source, text, asked); err != nil {
		return err
	}
	if earlier(q.Ask.Versions[0].Origin.Published, model.Publication{Day: q.Day, Zone: "Asia/Shanghai"}) {
		return model.ErrData
	}
	replied := make(map[content.ID]model.Publication)
	for i := range q.Replies {
		m := q.Replies[i]
		p, ok := asked[m.ReplyTo]
		if !ok || earlier(m.Sent, sent) {
			return model.ErrData
		}
		if err := m.validate(a.Source, text, replied); err != nil {
			return err
		}
		if earlier(m.Versions[0].Origin.Published, p) {
			return model.ErrData
		}
	}
	return nil
}

func (m Message) validate(source string, text bool, seen map[content.ID]model.Publication) error {
	if len(m.Versions) == 0 {
		return model.ErrData
	}
	if m.Sent != (model.Publication{}) {
		if _, err := model.LatestPublished([]model.VersionTimes{{Published: m.Sent}}); err != nil {
			return model.NewError(model.ErrData, err)
		}
	}
	var last content.Origin
	for _, v := range m.Versions {
		if _, dup := seen[v.Origin.ID]; dup || earlier(v.Origin.Published, m.Sent) {
			return model.ErrData
		}
		if err := validateVersion(source, v.Origin, v.Previous, last); err != nil {
			return err
		}
		if v.Withdrawn && (v.Previous == (content.ID{}) || v.Access != Metadata) {
			return model.ErrData
		}
		switch v.Access {
		case Provided:
			if !text {
				return model.ErrUnauthorized
			}
			if strings.TrimSpace(v.Text) == "" {
				return model.ErrData
			}
		case Metadata, Missing, Restricted:
			if v.Text != "" {
				return model.ErrUnauthorized
			}
		default:
			return model.ErrData
		}
		seen[v.Origin.ID] = v.Origin.Published
		last = v.Origin
	}
	return nil
}

// Questions 返回截至指定时点可见的完整问题线程，不按回复日期裁剪同一问题下的答复。
func (idx *Index) Questions(ctx context.Context, q Query) (model.Result[Thread], error) {
	v, err := idx.selectView(ctx, q, QA)
	if err != nil {
		return model.Result[Thread]{}, err
	}
	var out result[Thread]
	covered := make(map[string]bool)
	for _, a := range v.archives {
		complete := a.Status == Complete && !q.AsOf.After(a.Through)
		for _, r := range a.Questions {
			if err := ctx.Err(); err != nil {
				return model.Result[Thread]{}, err
			}
			if !q.Dates.Contains(r.Day) {
				continue
			}
			if visible, err := r.Ask.Versions[0].Origin.VisibleAt(q.AsOf); !visible && err == nil {
				continue
			}
			id, err := v.resolve(ctx, r.Day, r.Instrument)
			if err != nil {
				return model.Result[Thread]{}, err
			}
			if id == "" {
				continue
			}
			row := v.thread(r, id)
			if len(row.Ask.Versions) == 0 {
				continue
			}
			if err := out.add(row); err != nil {
				return model.Result[Thread]{}, err
			}
			if complete && row.State == Unanswered {
				covered[row.Key()] = true
			}
		}
	}
	// 先按问题本身的可见内容去重，再检查是否有完整窗口实际收录了该问题。
	// 其他窗口的缺页或过期仍由 selectView 单独报告。
	for key, i := range out.seen {
		if t := &out.rows[i].Value; t.State == Unanswered && !covered[key] {
			t.State = Unknown
		}
	}
	return out.finish(idx.source, v, func(t Thread) model.Date { return t.Day })
}

func (v *view) thread(q Question, id security.ID) Thread {
	t := Thread{Question: q, Security: id, State: Unknown}
	t.Replies = nil
	ask, known := v.message(q.Day, q.Ask)
	t.Ask = ask
	if len(ask.Versions) == 0 {
		return t
	}
	if failure := q.ReplyStatus.failure(); failure != nil {
		v.issue(q.Day, failure)
	}
	complete := known && q.ReplyStatus == Complete
	for _, m := range q.Replies {
		reply, certain := v.message(q.Day, m)
		complete = complete && certain
		if len(reply.Versions) == 0 {
			continue
		}
		if !slices.ContainsFunc(ask.Versions, func(r Version) bool { return r.Origin.ID == reply.ReplyTo }) {
			v.issue(q.Day, model.NewError(model.ErrNotCovered, model.ErrTimeUncertain))
			complete = false
			continue
		}
		t.Replies = append(t.Replies, reply)
	}
	switch {
	case ask.Withdrawn():
		t.State = QuestionWithdrawn
	case slices.ContainsFunc(t.Replies, func(m Message) bool { return !m.Withdrawn() }):
		t.State = Answered
	case len(t.Replies) > 0:
		t.State = RepliesWithdrawn
	case complete:
		t.State = Unanswered
	}
	return t
}

func (v *view) message(day model.Date, m Message) (Message, bool) {
	out := m
	out.Versions = nil
	if m.Sent.At != nil {
		at := *m.Sent.At
		out.Sent.At = &at
	}
	for _, r := range m.Versions {
		visible, err := r.Origin.VisibleAt(v.q.AsOf)
		if err != nil {
			v.issue(day, model.NewError(model.ErrNotCovered, err))
			return out, false
		}
		if !visible {
			break
		}
		if r.Access == Restricted {
			v.issue(day, model.NewError(model.ErrUnauthorized, nil))
		}
		r.Origin = r.Origin.Clone()
		out.Versions = append(out.Versions, r)
	}
	return out, true
}
