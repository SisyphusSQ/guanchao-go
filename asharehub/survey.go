package asharehub

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"unicode"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// SurveyQuery 限定一个接待日。Limit 最大 500，明确取正文时最大 20。
type SurveyQuery struct {
	DayQuery
	IncludeContent bool
}

func (q SurveyQuery) scope() (guanchao.Scope, error) {
	if q.IncludeContent {
		return q.DayQuery.scope(20)
	}
	return q.DayQuery.scope(500)
}

// Survey 是本次按接待日命中的原报，EventID 可能随上游修订改变。
// ParticipantCount 是来源保存的参与记录数，不能作为不同机构数或人数。
type Survey struct {
	Position
	EventID, Name, Method, Place string
	ParticipantCount             *int
	minutes                      string
	unavailable                  error
}

// Minutes 返回本次获权取得的文本，不能证明纪要的发布时间、完整性或实际版本。
func (v Survey) Minutes() (string, error) {
	if v.unavailable != nil {
		return "", v.unavailable
	}
	if v.minutes == "" {
		return "", model.ErrNotCovered
	}
	return v.minutes, nil
}

// String 不展开正文、名称或活动标识。
func (Survey) String() string { return "asharehub.Survey" }

// GoString 同样不展开原报。
func (v Survey) GoString() string { return v.String() }

// UnmarshalJSON 只读元数据。复用对象时清除之前获权的正文。
func (v *Survey) UnmarshalJSON(raw []byte) error {
	*v = Survey{}
	type fields Survey
	var next fields
	if err := json.Unmarshal(raw, &next); err != nil {
		return err
	}
	*v = Survey(next)
	return nil
}

// ParticipantQuery 从同版活动构造单事件请求，复制其参与记录数以便独立核对。
func (v Survey) ParticipantQuery(limit, maxPages int) ParticipantQuery {
	q := ParticipantQuery{DayQuery: DayQuery{ID: v.ID, Day: v.Day, Limit: limit, MaxPages: maxPages}, EventID: v.EventID}
	if v.ParticipantCount != nil {
		n := *v.ParticipantCount
		q.Expected = &n
	}
	return q
}

var surveyEndpoint = guanchao.NewEndpoint[SurveyQuery, Survey]("interaction.reported_surveys", SurveyQuery.scope)

// SurveyEndpoint 查询当前可取得的原报。仅按接待日过滤，不适用历史可见性回放。
func SurveyEndpoint() *guanchao.Endpoint[SurveyQuery, Survey] {
	ep := *surveyEndpoint
	return &ep
}

func (q SurveyQuery) fetch(ctx context.Context, cursor string) (guanchao.Page[Survey], error) {
	params := url.Values{}
	if q.IncludeContent {
		params.Set("include_content", "true")
	}
	return collect(ctx, cursor, InstitutionalSurveys, q.DayQuery, params, nil, q.decode)
}

func validKey(s string) bool {
	return s != "" && strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) < 0
}

func (q SurveyQuery) decode(pos Position, raw json.RawMessage) (string, Survey, error) {
	var w struct {
		identity
		Name    string
		Method  string `json:"rece_mode"`
		Place   string `json:"rece_place"`
		Count   *int   `json:"participant_count"`
		Content json.RawMessage
	}
	if !q.accepts(raw, &w.identity, &w) {
		return "", Survey{}, model.ErrProtocol
	}
	v := Survey{Position: pos, EventID: w.Event, Name: w.Name, Method: w.Method, Place: w.Place, ParticipantCount: w.Count}
	var issue error
	if w.Count != nil && *w.Count < 0 {
		v.ParticipantCount = nil
		issue = model.ErrData
	}
	if w.Count == nil || strings.TrimSpace(w.Method) == "" {
		issue = errors.Join(issue, model.ErrNotCovered)
	}
	if q.IncludeContent {
		var text string
		switch {
		case len(w.Content) == 0:
			v.unavailable = model.ErrNotCovered
		case json.Unmarshal(w.Content, &text) != nil:
			v.unavailable = model.ErrProtocol
		case strings.TrimSpace(text) == "":
			v.unavailable = model.ErrNotCovered
		default:
			if err := content.CheckTranscript([]byte(text), 0); err != nil {
				v.unavailable = model.NewError(model.ErrData, err)
			} else {
				v.minutes = text
			}
		}
	}
	return w.Event, v, errors.Join(issue, v.unavailable)
}

// ParticipantQuery 对应同一券、接待日和原报事件号。Limit 最大 1000。
// Expected 仅用于核对来源当时保存的参与记录数，缺少证据时留空。
type ParticipantQuery struct {
	DayQuery
	EventID  string
	Expected *int
}

func (q ParticipantQuery) scope() (guanchao.Scope, error) {
	if !validKey(q.EventID) || q.Expected != nil && *q.Expected < 0 {
		return guanchao.Scope{}, model.ErrInvalidRequest
	}
	return q.DayQuery.scope(1000)
}

// Participant 保留一条来源参与记录。ParticipantID 不标识机构。
// 不提供个人名单，不对空机构名推断身份。
type Participant struct {
	Position
	EventID, ParticipantID, Organization, OrganizationType string
}

var participantEndpoint = guanchao.NewEndpoint[ParticipantQuery, Participant]("interaction.reported_participants", ParticipantQuery.scope)

// ParticipantEndpoint 只查本次所选事件的原报参与记录，不顺带读取纪要。
func ParticipantEndpoint() *guanchao.Endpoint[ParticipantQuery, Participant] {
	ep := *participantEndpoint
	return &ep
}

func (q ParticipantQuery) fetch(ctx context.Context, cursor string) (guanchao.Page[Participant], error) {
	params := url.Values{"event_id": {q.EventID}}
	return collect(ctx, cursor, SurveyParticipants, q.DayQuery, params, q.Expected, q.decode)
}

func (q ParticipantQuery) decode(pos Position, raw json.RawMessage) (string, Participant, error) {
	var w struct {
		identity
		ID   string `json:"participant_id"`
		Org  string `json:"rece_org"`
		Kind string `json:"org_type"`
	}
	if !q.accepts(raw, &w.identity, &w) || w.Event != q.EventID || !validKey(w.ID) {
		return "", Participant{}, model.ErrProtocol
	}
	v := Participant{Position: pos, EventID: w.Event, ParticipantID: w.ID, Organization: w.Org, OrganizationType: w.Kind}
	if strings.TrimSpace(w.Org) == "" {
		return w.ID, v, model.ErrNotCovered
	}
	return w.ID, v, nil
}
