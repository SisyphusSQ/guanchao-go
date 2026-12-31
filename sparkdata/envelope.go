package sparkdata

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/internal/quotereport"

	"github.com/SisyphusSQ/guanchao-go/v2/internal/strictjson"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type payload struct {
	Operation string
	Rows      json.RawMessage
	Provider  *struct {
		Operation string
		Raw       *struct {
			Success *bool
			Code    json.RawMessage
			Data    *struct {
				Code json.RawMessage
				Data *struct{ Rows json.RawMessage }
			}
		}
	} `json:"provider_data"`
}

type envelope struct {
	Meta struct {
		Schema    string `json:"schema_version"`
		Generated string `json:"generated_at"`
		Contract  struct {
			Currency string
			Units    json.RawMessage
			label    string
			fields   map[string]string
		}
	}
	Data  *payload
	Error json.RawMessage
}

func request(ctx context.Context, op string, params map[string]any) (envelope, []json.RawMessage, model.Instant, error) {
	var at model.Instant
	body, err := json.Marshal(map[string]any{"parameters": params})
	if err != nil {
		return envelope{}, nil, at, model.ErrInvalidRequest
	}
	r, err := guanchao.DoHTTP(ctx, guanchao.HTTPRequest{Method: http.MethodPost, URL: operations + op, Body: body, ContentType: "application/json", RequireAuth: true})
	if err != nil {
		if r.StatusCode == http.StatusBadRequest {
			err = model.NewError(model.ErrInvalidRequest, err)
		}
		return envelope{}, nil, at, err
	}
	at, err = quotereport.Received(r)
	if err != nil {
		return envelope{}, nil, at, err
	}
	e, rows, err := unpack(op, r.Body, at)
	return e, rows, at, err
}

func good(code json.RawMessage, want string) bool {
	return code == nil || string(code) == want || string(code) == `"`+want+`"`
}

// 产品说明列出 data.rows，通用网关可能保留 provider_data.raw 及两层业务码。
// 响应同时有两套数据时拒绝选择，避免忽略内层失败。
func unpack(operation string, body []byte, received model.Instant) (envelope, []json.RawMessage, error) {
	var e envelope
	if strictjson.DecodeExtensible(body, &e) != nil || e.Data == nil || e.Data.Operation != operation || e.Error != nil && string(e.Error) != "null" {
		return e, nil, model.ErrProtocol
	}
	raw := e.Data.Rows
	if p := e.Data.Provider; p != nil {
		r := p.Raw
		if raw != nil || p.Operation != operation || r == nil || r.Success != nil && !*r.Success || !good(r.Code, "0") || r.Data == nil || !good(r.Data.Code, "200") || r.Data.Data == nil {
			return e, nil, model.ErrProtocol
		}
		raw = r.Data.Data.Rows
	}
	var rows []json.RawMessage
	if json.Unmarshal(raw, &rows) != nil || rows == nil || len(rows) > 10000 {
		return e, nil, model.ErrProtocol
	}
	if e.Meta.Generated != "" {
		at, err := model.ParseInstant(e.Meta.Generated)
		if err != nil || at.Time().After(received.Time()) {
			return e, nil, model.NewError(model.ErrData, model.ErrInvalidTime)
		}
	}
	// 产品页用整体标签，通用网关还允许按字段给单位。两者均未承诺缺省倍率。
	c := &e.Meta.Contract
	if c.Units != nil && json.Unmarshal(c.Units, &c.label) != nil && json.Unmarshal(c.Units, &c.fields) != nil {
		return e, nil, model.ErrProtocol
	}
	return e, rows, nil
}
