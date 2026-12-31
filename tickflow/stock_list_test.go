package tickflow_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func instrument(code, exchange string) string {
	return fmt.Sprintf(`{"symbol":"%s.%s","exchange":"%s","code":"%s","name":"示例","region":"CN","type":"stock","ext":{"type":"cn_equity","listing_date":"2024-01-02"}}`, code, exchange, exchange, code)
}

func market(exchange string, count int, items ...string) providertest.Reply {
	return reply(fmt.Sprintf(`{"exchange":%q,"count":%d,"data":[%s]}`, exchange, count, strings.Join(items, ",")))
}

func directoryClient(t *testing.T, r *providertest.Recorder, options ...guanchao.Option) *guanchao.Client {
	t.Helper()
	c, err := tickflow.NewDirectoryClient(security.StockListConfig{Transport: r}, options...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestStockDirectory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := instrument("000008", "SZ")
		r := providertest.NewRecorder(time.Now(),
			market("SH", 1, instrument("000008", "SH")),
			market("SZ", 2, s, strings.Replace(instrument("000001", "SZ"), `,"listing_date":"2024-01-02"`, "", 1)),
			market("BJ", 1, instrument("920008", "BJ")), reply(`{"data":[`+s+`]}`))
		c := directoryClient(t, r, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
		out, total, err := guanchao.QueryWithTotal(t.Context(), c, security.StockListEndpoint(), selected, security.StockListRequest{})
		if err != nil || total != nil || out.Completeness != model.Complete || len(out.Records) != 4 || len(r.Calls()) != 3 {
			t.Fatalf("state=%v records=%d total=%v err=%v", out.Completeness, len(out.Records), total, err)
		}
		item, err := security.FindStock(out, sz)
		if err != nil || item.Value.Symbol != "000008.SZ" || item.Value.Listing != "" || item.Value.Currency != "" || item.Value.ObservedOn != "" || item.Value.ListedOn != "2024-01-02" ||
			item.Meta.Precision != model.PrecisionUnknown || item.Meta.Collected.Time().Sub(out.Meta.Collected.Time()) < time.Second {
			t.Fatalf("metadata or page time: %v", err)
		}
		if _, err := json.Marshal(out); err != nil {
			t.Fatal(err)
		}
		id := sz
		id.Venue = ""
		if err := guanchao.Check(c, security.StockDetailEndpoint(), selected, id); !errors.Is(err, model.ErrInvalidRequest) {
			t.Fatal("bare code accepted")
		}
		d, err := guanchao.Query(t.Context(), c, security.StockDetailEndpoint(), selected, sz)
		if err != nil || len(d.Records) != 1 || d.Records[0].Value != item.Value || len(r.Calls()) != 4 {
			t.Fatalf("detail=%d err=%v", len(d.Records), err)
		}
	})
}

func TestStockDirectoryInterruption(t *testing.T) {
	first := market("SH", 1, instrument("000008", "SH"))
	second := instrument("000008", "SZ")
	third := market("BJ", 1, instrument("920008", "BJ"))
	for _, tc := range []struct {
		name        string
		response    providertest.Reply
		cause       error
		rows, calls int
	}{
		{"missing venue", market("SZ", 0), guanchao.ErrTruncated, 1, 2},
		{"wrong venue", third, model.ErrProtocol, 1, 2},
		{"missing count", reply(`{"exchange":"SZ","data":[]}`), model.ErrProtocol, 1, 2},
		{"truncated", market("SZ", 4, second), guanchao.ErrTruncated, 2, 2},
		{"invalid count", market("SZ", 0, second), model.ErrProtocol, 2, 2},
		{"wrong suffix", market("SZ", 1, strings.Replace(second, ".SZ", ".SH", 1)), model.ErrInvalidInstrumentID, 1, 2},
		{"duplicate", market("SZ", 2, second, second), guanchao.ErrKeyConflict, 1, 2},
		{"access denied", providertest.Reply{Status: http.StatusForbidden}, model.ErrUnauthorized, 1, 2},
		{"rate limited", providertest.Reply{Status: http.StatusTooManyRequests}, model.ErrRateLimited, 1, 2},
		{"page budget", market("SZ", 1, second), guanchao.ErrPageLimit, 1, 1},
		{"cancel", market("SZ", 1, second), context.Canceled, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := providertest.NewRecorder(time.Now(), first, tc.response, third)
				var opts []guanchao.Option
				if tc.cause == guanchao.ErrPageLimit {
					opts = append(opts, guanchao.WithPageLimit(1))
				}
				c := directoryClient(t, r, opts...)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var out model.Result[security.StockProfile]
				var err error
				done := make(chan struct{})
				go func() {
					out, err = guanchao.Query(ctx, c, security.StockListEndpoint(), selected, security.StockListRequest{})
					close(done)
				}()
				if tc.cause == context.Canceled {
					synctest.Wait()
					cancel()
				}
				<-done
				if !errors.Is(err, tc.cause) || !errors.Is(err, model.ErrPartial) || out.Completeness != model.Partial || len(out.Records) != tc.rows || len(r.Calls()) != tc.calls {
					t.Fatalf("state=%v records=%d calls=%d err=%v", out.Completeness, len(out.Records), len(r.Calls()), err)
				}
			})
		})
	}
}

func TestStockDetailRequiresExactIdentity(t *testing.T) {
	for _, tc := range []struct {
		body string
		kind error
	}{
		{`{"data":[]}`, model.ErrNotCovered},
		{`{"data":null}`, model.ErrProtocol},
		{`{"data":[` + instrument("000008", "SH") + `]}`, model.ErrProtocol},
		{`{"data":[` + instrument("000001", "SZ") + `]}`, model.ErrProtocol},
		{`{"data":[` + instrument("000008", "SZ") + "," + instrument("000008", "SZ") + `]}`, model.ErrProtocol},
	} {
		r := providertest.NewRecorder(time.Now(), reply(tc.body))
		result, err := guanchao.Query(t.Context(), directoryClient(t, r), security.StockDetailEndpoint(), selected, sz)
		if !errors.Is(err, tc.kind) || len(result.Records) != 0 || result.Empty() {
			t.Fatalf("state=%v err=%v", result.Completeness, err)
		}
	}
}
