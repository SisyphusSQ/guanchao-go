package research_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/content"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/research"
)

var naturalSelection = guanchao.Selection{Source: "caller-provider", Method: model.MethodCustom}

func TestNaturalOptInAndIntersection(t *testing.T) {
	ctx := context.Background()
	a, b := report("A"), report("B")
	idx := open(t, archive(a, b))
	c := client(t, idx)
	ep := research.NaturalEndpoint()
	request := research.NaturalQuery{Filters: query, Prompt: "自编筛选条件", Confirm: true}
	call := func() (model.Result[research.Item], error) {
		return guanchao.Query(ctx, c, ep, naturalSelection, request)
	}
	if _, err := call(); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	permitted := false
	auth, matched := 0, 0
	reply := research.Matches{Complete: true, IDs: []content.ID{a.Origin.ID, a.Origin.ID}}
	service := research.NaturalProvider{
		Authorize: func(ctx context.Context, catalog research.Catalog) (bool, error) {
			auth++
			if catalog != market {
				t.Fatal("授权目录不一致")
			}
			return permitted, nil
		},
		Match: func(ctx context.Context, catalog research.Catalog, prompt string) (research.Matches, error) {
			matched++
			if !permitted || prompt != request.Prompt || catalog != market {
				t.Fatal("提示或目录不符合授权")
			}
			return reply, nil
		},
	}
	if err := idx.RegisterNatural(c, naturalSelection.Source, market, service); err != nil {
		t.Fatal(err)
	}
	if _, err := guanchao.Query(ctx, c, research.SearchEndpoint(), selection, query); err != nil || auth != 0 || matched != 0 {
		t.Fatal("普通查询调用了服务", err)
	}
	request.Confirm = false
	if _, err := call(); !errors.Is(err, model.ErrUnauthorized) || auth != 0 || matched != 0 {
		t.Fatal(err, auth, matched)
	}
	request.Confirm = true
	if _, err := call(); !errors.Is(err, model.ErrUnauthorized) || auth != 1 || matched != 0 {
		t.Fatal(err, auth, matched)
	}
	permitted = true
	r, err := call()
	if err != nil || len(r.Records) != 1 || r.Records[0].Value.Origin.ID != a.Origin.ID || matched != 1 {
		t.Fatal(r, err, matched)
	}
	request.Filters.ID = b.Origin.ID
	if r, err = call(); err != nil || !r.Empty() {
		t.Fatal(r, err)
	}
	request.Filters = query
	reply.Complete = false
	if r, err = call(); !errors.Is(err, guanchao.ErrTruncated) || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	reply.IDs[0].Namespace = "other"
	if _, err = call(); !errors.Is(err, model.ErrProtocol) {
		t.Fatal(err)
	}
	before := auth
	request.Filters.Catalog.Source = "other"
	if _, err = call(); !errors.Is(err, model.ErrUnsupported) || auth != before {
		t.Fatal(err, auth)
	}
}

func TestNaturalDiagnostics(t *testing.T) {
	idx := open(t, archive(report("A")))
	request := research.NaturalQuery{Filters: query, Confirm: true, Prompt: "private message"}
	if strings.Contains(fmt.Sprintf("%+v %#v", request, request), "private") {
		t.Fatal("请求摘要包含提示")
	}
	if data, err := json.Marshal(request); err == nil || strings.Contains(string(data), "private") {
		t.Fatal("错误地序列化了提示")
	}
	private := errors.New("private authorization or message")
	for _, authError := range []bool{true, false} {
		c := client(t, idx)
		err := idx.RegisterNatural(c, naturalSelection.Source, market, research.NaturalProvider{
			Authorize: func(context.Context, research.Catalog) (bool, error) {
				if authError {
					return false, errors.Join(private, model.ErrUnauthorized)
				}
				return true, nil
			},
			Match: func(context.Context, research.Catalog, string) (research.Matches, error) {
				if authError {
					t.Fatal("拒权后仍发送提示")
				}
				return research.Matches{}, private
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		result, err := guanchao.Query(context.Background(), c, research.NaturalEndpoint(), naturalSelection, request)
		want := model.ErrTransport
		if authError {
			want = model.ErrUnauthorized
		}
		if !errors.Is(err, want) || errors.Is(err, private) || strings.Contains(fmt.Sprintf("%#v %+v", err, err), "private") || len(result.Records) != 0 {
			t.Fatal("服务错误分类或脱敏不符合预期")
		}
	}
}
