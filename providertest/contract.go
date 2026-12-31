package providertest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// ErrNotRun 表示没有可执行用例，或真实验证前置条件不具备。不能记为通过。
var ErrNotRun = errors.New("providertest: not run")

// Violation 只保留公开定位信息，不包含请求、错误原文、响应或游标。
type Violation struct {
	Source  string
	Case    string
	Stage   string
	Field   string
	Problem string
}

func (v *Violation) Error() string {
	return fmt.Sprintf("provider %s, case %s, stage %s, field %s: %s", v.Source, v.Case, v.Stage, v.Field, v.Problem)
}

// Case 描述一个端点的一次独立验证。Name、Stage 和 Field 使用可公开的固定标识。
// Replies 每条对应一次预期 HTTP 请求。纯本地来源可不提供 Replies。
// 无有效响应时 WantState 留空，此时须填写 WantError。WantRows 为成功保留的记录数。
// Inspect 可补充字段值、单位、失败范围或来源特有的错误判断。不要比较整段响应。
type Case[Q, T any] struct {
	Name      string
	Request   Q
	At        time.Time
	Replies   []Reply
	WantState model.Completeness
	WantRows  int
	WantError error
	Stage     string
	Field     string
	Inspect   func(model.Result[T], error) error
}

// Suite 仅针对一个实际支持的能力。Setup 为每个离线用例创建新的客户端，
// 必须将待测来源的读取绑定到传入的 Recorder 或自有内存输入。
type Suite[Q, T any] struct {
	Endpoint  *guanchao.Endpoint[Q, T]
	Selection guanchao.Selection
	Setup     func(*Recorder) (*guanchao.Client, error)
}

// Run 独立执行给定用例，收集所有契约偏差。调用环境已取消时不再执行后续用例。
// 零返回值表示所有给定离线用例通过，不涉及线上权限或真实数据覆盖。
func (s Suite[Q, T]) Run(ctx context.Context, cases ...Case[Q, T]) error {
	if len(cases) == 0 || s.Setup == nil {
		return ErrNotRun
	}
	var problems []error
	for _, tc := range cases {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(problems, err)...)
		}
		if err := s.run(ctx, tc); err != nil {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}

func (s Suite[Q, T]) run(ctx context.Context, tc Case[Q, T]) error {
	problem := func(stage, what string) error {
		return &Violation{Source: s.Selection.Source, Case: tc.Name, Stage: stage, Field: tc.Field, Problem: what}
	}
	if tc.WantState == "" && tc.WantError == nil {
		return problem("fixture", "expected outcome missing")
	}
	recorder := NewRecorder(tc.At, tc.Replies...)
	client, err := s.Setup(recorder)
	if err != nil || client == nil {
		return problem("setup", "registration failed")
	}
	if err := guanchao.Check(client, s.Endpoint, s.Selection, tc.Request); err != nil {
		return problem("capability", "request outside registered scope or use")
	}
	if len(recorder.Calls()) != 0 {
		return problem("setup", "unexpected request before dispatch")
	}
	got, err := guanchao.Query(ctx, client, s.Endpoint, s.Selection, tc.Request)
	if stop := ctx.Err(); stop != nil {
		return stop
	}
	stage := tc.Stage
	if stage == "" {
		stage = "result"
	}
	if !errors.Is(err, tc.WantError) {
		return problem(stage, "unexpected error category")
	}
	if got.Completeness != tc.WantState {
		return problem(stage, "unexpected completeness")
	}
	if len(got.Records) != tc.WantRows {
		return problem(stage, "unexpected record count")
	}
	if len(recorder.Calls()) != len(tc.Replies) {
		return problem("transport", "unexpected request count")
	}
	if tc.Inspect != nil && tc.Inspect(got, err) != nil {
		return problem(stage, "field or evidence mismatch")
	}
	return nil
}

// RunLive 明确使用已核权并配置好的在线客户端，不调用离线 Setup。
// 缺少用户授权、凭据或验证样本时调用方应传 nil，返回 ErrNotRun 而不请求。
// 有真实返回时仍须按业务字段、覆盖与独立依据判断是否通过。
func (s Suite[Q, T]) RunLive(ctx context.Context, authorized *guanchao.Client, q Q) (model.Result[T], error) {
	if authorized == nil || s.Selection.Method != model.MethodOnline {
		return model.Result[T]{}, ErrNotRun
	}
	if err := guanchao.Check(authorized, s.Endpoint, s.Selection, q); err != nil {
		return model.Result[T]{}, errors.Join(ErrNotRun, err)
	}
	return guanchao.Query(ctx, authorized, s.Endpoint, s.Selection, q)
}
