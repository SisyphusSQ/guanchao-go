package usgs_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/usgs"
)

const body = `{"recordCount":1,"pageRowStart":0,"records":[{"indexId":"mcs2025","doi":"10.3133/mcs2025","publicationYear":"2025","publisher":"U.S. Geological Survey","edition":"1.2 (sample)","title":"模拟年报","publicationDate":"2025-01-31","publishedDate":"2025-01-31","revisedDate":"2025-03-03","displayToPublicDate":"2025-01-31T09:53:00","seriesTitle":{"code":"MCS"},"noUsgsAuthors":false,"links":[{"url":"https://pubs.usgs.gov/periodicals/mcs2025/mcs2025.pdf","size":"1 MB","type":{"text":"Document"},"linkFileType":{"text":"pdf"}}]}]}`

var sel = guanchao.Selection{Source: usgs.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}

func lookup(t *testing.T, raw string) (model.Result[usgs.Report], error) {
	t.Helper()
	rec := providertest.NewRecorder(time.Time{}, providertest.Reply{Status: 200, Header: http.Header{"Content-Type": {"application/json;charset=UTF-8"}}, Body: raw})
	c, err := usgs.NewClient(usgs.Config{Transport: rec}, guanchao.WithEnvironment(guanchao.Server))
	if err != nil {
		t.Fatal(err)
	}
	return guanchao.Query(t.Context(), c, usgs.AnnualEndpoint(), sel, 2025)
}

func TestDirectory(t *testing.T) {
	r, err := lookup(t, body)
	if err != nil || len(r.Records) != 1 || r.Meta.Collected == nil {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value
	if v.Edition != "1.2 (sample)" || v.RevisedDate != "2025-03-03" || v.PublishedDate != "2025-01-31" || !v.PDFListed || v.PublicTime != "2025-01-31T09:53:00" {
		t.Fatal(v)
	}
	for _, tc := range []struct {
		from, to string
		want     error
		n        int
	}{
		{"pubs.usgs.gov", "other.invalid", model.ErrNotCovered, 1},
		{"mcs2025.pdf", "mcs2025.pdf?signature=none", model.ErrProtocol, 1},
		{"10.3133", "10.0000", model.ErrData, 0},
		{"false", "true", model.ErrNotCovered, 1},
		{`"recordCount":1`, `"recordCount":6`, guanchao.ErrTruncated, 1},
	} {
		r, err := lookup(t, strings.Replace(body, tc.from, tc.to, 1))
		if !errors.Is(err, tc.want) || len(r.Records) != tc.n {
			t.Fatal(tc, r, err)
		}
	}
}

func TestOpenPDF(t *testing.T) {
	r, err := lookup(t, body)
	if err != nil {
		t.Fatal(err)
	}
	v := r.Records[0].Value
	prefix := "%PDF-1.7\n1 0 obj\n<</Type/Catalog>>\nendobj\n"
	pdf := prefix + fmt.Sprintf("xref\n0 2\n0000000000 65535 f \n0000000009 00000 n \ntrailer\n<</Root 1 0 R/Size 2>>\nstartxref\n%d\n%%%%EOF\n", len(prefix))
	open := func(v usgs.Report, allow bool, status int, mime, b string, n int) error {
		t.Helper()
		rec := providertest.NewRecorder(time.Time{}, providertest.Reply{Status: status, Header: http.Header{"Content-Type": {mime}}, Body: b})
		c, err := usgs.NewClient(usgs.Config{Transport: rec, AllowPDF: func(_ context.Context, e usgs.Entry) bool { return allow && e.DOI == "10.3133/mcs2025" }}, guanchao.WithEnvironment(guanchao.Server))
		if err != nil {
			t.Fatal(err)
		}
		d, err := usgs.OpenPDF(t.Context(), c, sel, v)
		if len(rec.Calls()) != n {
			t.Fatal(err, len(rec.Calls()))
		}
		if err == nil {
			defer d.Close()
			file, err := io.ReadAll(d)
			if err != nil || string(file) != pdf || d.Bytes != int64(len(pdf)) || d.Received.Time().IsZero() {
				t.Fatal("原件长度或格式不符")
			}
		} else if d != nil {
			t.Fatal("失败时返回了原件")
		}
		return err
	}
	const mime = "application/pdf"
	if err := open(v, true, 200, mime, pdf, 1); err != nil {
		t.Fatal(err)
	}
	if err := open(v, false, 200, mime, pdf, 0); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		status    int
		mime, raw string
		want      error
	}{
		{403, mime, pdf, model.ErrUnauthorized},
		{429, mime, pdf, model.ErrRateLimited},
		{206, mime, pdf, content.ErrInterrupted},
		{200, "text/html", "bad", content.ErrMediaType},
		{200, mime, "%PDF-1.7\n", content.ErrInvalidPDF},
	} {
		if err := open(v, true, tc.status, tc.mime, tc.raw, 1); !errors.Is(err, tc.want) {
			t.Fatal(tc.status, err)
		}
	}
	saved, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	v.Edition = "2"
	if err := open(v, true, 200, mime, pdf, 0); !errors.Is(err, content.ErrUnavailable) {
		t.Fatal(err)
	}
	if err := json.Unmarshal(saved, &v); err != nil {
		t.Fatal(err)
	}
	if err := open(v, true, 200, mime, pdf, 0); !errors.Is(err, content.ErrUnavailable) {
		t.Fatal(err)
	}
}
