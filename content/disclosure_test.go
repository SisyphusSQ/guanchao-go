package content_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/content"
	"github.com/SisyphusSQ/guanchao-go/disclosure"
	"github.com/SisyphusSQ/guanchao-go/model"
)

func TestDisclosureAttachment(t *testing.T) {
	ctx := t.Context()
	file := pdf(false)
	requested := request(content.PDF, "attachment-1")
	row := disclosure.Record{Day: "2025-07-06", Event: disclosure.Original, Origin: requested.Origin, Instrument: model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000001"}}
	item := disclosure.Item{Kind: disclosure.Notice, ID: row.Origin.ID, Day: row.Day, Event: row.Event, Sources: []disclosure.Record{row}}
	q := disclosure.DocumentRequest{Source: item.ID, Kind: content.PDF, Part: requested.Part, AsOf: requested.AsOf, ExpectedBytes: int64(len(file))}
	res, err := item.Resource(q)
	if err != nil {
		t.Fatal(err)
	}
	var sent atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent.Add(1)
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write(file)
	}))
	defer server.Close()
	c := guanchao.NewClient(guanchao.WithHTTP(guanchao.HTTPConfig{Source: source, Origin: server.URL, Transport: server.Client().Transport, MaxResponseBytes: 1024}))
	err = content.RegisterRemote(c, source, model.MarketCN, content.PDF, func(ctx context.Context, r content.Resource) (content.Target, error) {
		if r.Origin.ID != q.Source || r.Part != q.Part {
			return content.Target{}, model.ErrUnauthorized
		}
		return content.Target{URL: server.URL + "/private?signature=private"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	other := res
	other.Part = "attachment-2"
	if _, err := content.OpenRemote(ctx, c, source, other); !errors.Is(err, model.ErrUnauthorized) || sent.Load() != 0 {
		t.Fatal(err)
	}
	doc, err := content.OpenRemote(ctx, c, source, res)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(doc)
	if err != nil || doc.Close() != nil || sent.Load() != 1 || !bytes.Equal(file, data) {
		t.Fatal("公告附件核对失败")
	}
	if _, err := content.OpenFile(ctx, res, io.NopCloser(bytes.NewReader(file[:len(file)-1])), 1024); !errors.Is(err, content.ErrInterrupted) {
		t.Fatal(err)
	}
}
