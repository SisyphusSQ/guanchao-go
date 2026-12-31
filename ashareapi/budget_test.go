package ashareapi

import (
	"errors"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"testing"
	"time"
)

func TestAnonymousRowBudget(t *testing.T) {
	now := time.Now()
	p := provider{}
	for range 65 {
		p.calls = append(p.calls, usage{now, 30})
	}
	p.calls = append(p.calls, usage{now, 20})
	if err := p.available(now); err != nil {
		t.Fatal("少于 30 条的成功请求按实计数", err)
	}
	p.calls = append(p.calls, usage{now, 1})
	if !errors.Is(p.available(now), model.ErrQuota) || p.available(now.Add(24*time.Hour)) != nil {
		t.Fatal("日额和恢复错误")
	}
}

func TestUnknownReasonDoesNotExposeRawText(t *testing.T) {
	if safeReason("https://example.invalid/?key=private") != "other" || safeReason("") != "" || safeReason("rate_limited") != "rate_limited" {
		t.Fatal("降级原因只能保留公开类别")
	}
}
