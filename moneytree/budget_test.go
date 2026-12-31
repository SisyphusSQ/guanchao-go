package moneytree

import (
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestSigningWindows(t *testing.T) {
	start := time.Unix(0, 0)
	for _, tc := range []struct {
		count            int
		interval, window time.Duration
		want             error
	}{
		{5, 10 * time.Second, time.Minute, model.ErrRateLimited},
		{50, 70 * time.Second, time.Hour, model.ErrRateLimited},
		{200, 7 * time.Minute, 24 * time.Hour, model.ErrQuota},
	} {
		var p provider
		for i := range tc.count {
			at := start.Add(time.Duration(i) * tc.interval)
			if err := p.budget(at); err != nil {
				t.Fatal("early refusal", err)
			}
			p.issued = append(p.issued, at)
		}
		release := start.Add(tc.window)
		var limit *LimitError
		if err := p.budget(release.Add(-time.Second)); !errors.Is(err, tc.want) || !errors.As(err, &limit) || limit.RetryAfter != time.Second {
			t.Fatal("budget not enforced", tc.window, err)
		}
		if err := p.budget(release); err != nil {
			t.Fatal("expired request still counted", tc.window, err)
		}
	}
}
