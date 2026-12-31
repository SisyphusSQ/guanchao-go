package meoz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/ashare"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/builtin"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	// InteractiveQA 是猫爪历史库的沪深 A 股投资者问答产品。
	InteractiveQA Product = "interactive_qa"
	qaFields              = "symbol,event_date,qa_id,question_time,answer_time,revision_no,version_ambiguous"
	qaTextFields          = "symbol,event_date,qa_id,question_time,question,answer_time,answer,revision_no,version_ambiguous"
)

// ErrAmbiguousAnswer 表示原报明确提示同一最新回答时间有多种正文。
var ErrAmbiguousAnswer = errors.New("meoz: ambiguous answer versions")

// QAQuery 以本人已核原码与场所的单只股票、单个回答日查全部留存版本。
// IncludeText 只在获权阅读提问和答复时使用。历史接口不能证明未答或撤回。
type QAQuery struct {
	HistoryQuery
	ID          model.InstrumentID
	IncludeText bool
}

func (q QAQuery) scope() (guanchao.Scope, error) {
	s, err := q.HistoryQuery.scope()
	if err != nil || q.ID.Validate() != nil {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	if !ashare.InSHSZRange(q.ID) {
		return guanchao.Scope{}, model.ErrUnsupported
	}
	if q.Day < "2026-06-26" {
		return guanchao.Scope{}, model.ErrNotCovered
	}
	s.Venue = q.ID.Venue
	return s, nil
}

// ReportedQA 只保留原始修订版本，不按顺序或时间挑选最终答复。
// Asked、Answered 是来源报告的北京时间，不能当作公开或修订时间。
// QAID 必须结合证券身份使用。需获权正文时用 Question 和 Answer 分别读取。
type ReportedQA struct {
	HistoryPosition
	ID               model.InstrumentID
	Day              model.Date
	QAID             string
	Asked, Answered  model.Instant
	Revision         int64
	Ambiguous        bool
	question, answer qaBody
}

type qaBody struct {
	text string
	err  error
}

func (b qaBody) read() (string, error) {
	if b.err != nil {
		return "", b.err
	}
	if b.text == "" {
		return "", model.ErrNotCovered
	}
	return b.text, nil
}

// Question 返回当前响应内已获权的问题。未请求、缺失或元数据回读时不可用。
func (v ReportedQA) Question() (string, error) { return v.question.read() }

// Answer 返回当前响应内已获权的答复。缺文字不能解读为未答。
func (v ReportedQA) Answer() (string, error) { return v.answer.read() }

// String 不展开原文或问答编号。
func (ReportedQA) String() string { return "meoz.ReportedQA" }

// GoString 调试输出同样不展开原文。
func (v ReportedQA) GoString() string { return v.String() }

// UnmarshalJSON 只恢复元数据。复用对象时先清空上一件的正文。
func (v *ReportedQA) UnmarshalJSON(raw []byte) error {
	*v = ReportedQA{}
	type fields ReportedQA
	var item fields
	if err := json.Unmarshal(raw, &item); err != nil {
		return err
	}
	*v = ReportedQA(item)
	return nil
}

var qaEndpoint = guanchao.NewEndpoint[QAQuery, ReportedQA]("interaction.reported_qa", QAQuery.scope)

// QAEndpoint 查询历史库沪深单券的回答日原报。版本状态和公开时点另核。
func QAEndpoint() *guanchao.Endpoint[QAQuery, ReportedQA] { ep := *qaEndpoint; return &ep }

func registerQA(c *guanchao.Client, allowText bool) error {
	var scopes []guanchao.Scope
	for _, v := range []model.Venue{model.VenueXSHG, model.VenueXSHE} {
		s := historyScope
		s.Venue = v
		scopes = append(scopes, s)
	}
	fetch := func(ctx context.Context, q QAQuery, cursor string) (guanchao.Page[ReportedQA], error) {
		if q.IncludeText && !allowText {
			return guanchao.Page[ReportedQA]{}, model.NewError(model.ErrUnauthorized, guanchao.ErrPermissionDenied)
		}
		symbol := q.ID.Code + ".SH"
		if q.ID.Venue == model.VenueXSHE {
			symbol = q.ID.Code + ".SZ"
		}
		page, err := q.product().fetchFor(ctx, q.HistoryQuery, cursor, symbol)
		if err == nil {
			q.checkRows(&page.Result)
		}
		return page, err
	}
	return guanchao.RegisterFor(c, QAEndpoint(), Source, model.MethodOnline, scopes, builtin.Bind(Source, model.MethodOnline, fetch), guanchao.Local|guanchao.Server|guanchao.Scheduled)
}

// ReadQA 读取获权的同一股票、回答日和 version=all 的分页文件。
// 未选择 IncludeText 时仅接收不含正文的七列文件。
func ReadQA(ctx context.Context, q QAQuery, pages ...HistoryPage) (model.Result[ReportedQA], error) {
	if _, err := q.scope(); err != nil {
		return model.Result[ReportedQA]{}, err
	}
	r, err := q.product().read(ctx, q.HistoryQuery, pages)
	if err != nil && len(r.Records) == 0 {
		return r, err
	}
	q.checkRows(&r)
	return r, r.Err()
}

func (q QAQuery) product() historyProduct[ReportedQA] {
	fields := qaFields
	if q.IncludeText {
		fields = qaTextFields
	}
	return historyProduct[ReportedQA]{product: InteractiveQA, fields: fields, decode: q.decode}
}

func (q QAQuery) decode(r historyRow) (ReportedQA, error) {
	v := ReportedQA{HistoryPosition: r.HistoryPosition, ID: q.ID, Day: q.Day, QAID: r.text("qa_id")}
	d, err := compactDate(r.text("event_date"))
	if err != nil || d != q.Day || r.symbol() != q.ID.Code || v.QAID == "" {
		return ReportedQA{}, model.ErrData
	}
	var rev *int64
	var ambiguous *bool
	if json.Unmarshal(r.get("revision_no"), &rev) != nil || rev == nil || json.Unmarshal(r.get("version_ambiguous"), &ambiguous) != nil || ambiguous == nil {
		return ReportedQA{}, model.ErrData
	}
	v.Revision, v.Ambiguous = *rev, *ambiguous
	stamp := func(name string) (model.Instant, error) {
		s := r.text(name)
		if len(s) != len(time.DateTime) || s[10] != ' ' {
			return model.Instant{}, model.ErrInvalidTime
		}
		return model.ParseInstant(s[:10] + "T" + s[11:] + "+08:00")
	}
	v.Asked, err = stamp("question_time")
	if err != nil {
		return ReportedQA{}, model.ErrInvalidTime
	}
	v.Answered, err = stamp("answer_time")
	if err != nil || v.Answered.Time().Before(v.Asked.Time()) || v.Answered.Time().Format(time.DateOnly) != string(q.Day) {
		return ReportedQA{}, model.ErrInvalidTime
	}
	if q.IncludeText {
		v.question = readBody(r.get("question"))
		v.answer = readBody(r.get("answer"))
	}
	return v, nil
}

func readBody(raw json.RawMessage) qaBody {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return qaBody{err: model.ErrProtocol}
	}
	if strings.TrimSpace(s) == "" {
		return qaBody{err: model.ErrNotCovered}
	}
	if err := content.CheckTranscript([]byte(s), 0); err != nil {
		return qaBody{err: err}
	}
	return qaBody{text: s}
}

func (q QAQuery) checkRows(r *model.Result[ReportedQA]) {
	type key struct {
		id       string
		revision int64
	}
	seen := make(map[key]bool, len(r.Records))
	for _, row := range r.Records {
		v := row.Value
		fail := func(name string, err error) {
			if err == nil {
				return
			}
			r.Failures = append(r.Failures, model.Failure{Instrument: &v.ID, Object: fmt.Sprintf("row.%d.%s", v.Offset+v.Row, name), Coverage: r.Meta.Coverage, Err: model.NewError(historyKind(err), err)})
			r.Completeness = model.Partial
		}
		k := key{v.QAID, v.Revision}
		if seen[k] {
			fail("identity", model.NewError(model.ErrData, guanchao.ErrKeyConflict))
		}
		seen[k] = true
		if v.Ambiguous {
			fail("version", model.NewError(model.ErrData, ErrAmbiguousAnswer))
		}
		if q.IncludeText {
			fail("question", v.question.err)
			fail("answer", v.answer.err)
		}
	}
}
