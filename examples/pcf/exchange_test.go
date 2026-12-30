package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/pcf"
)

func TestExchange(t *testing.T) {
	args := []string{"-symbol", "509907.SH", "-day", "2025-07-07"}
	var out bytes.Buffer
	input := strings.NewReader(sample)
	if err := exchange(args, input, &out); err == nil || input.Len() != len(sample) {
		t.Fatal("未确认用途时不应读取清单")
	}
	args = append(args, "-research")
	if err := exchange(args, input, &out); err != nil || !strings.Contains(out.String(), "禁止 1 允许 0 必须 0 退补 1") ||
		strings.Contains(out.String(), "600077") {
		t.Fatal("统计应按实际替代规则汇总并省略成分明细", err)
	}
	args[3] = "2025-07-08"
	out.Reset()
	var at *pcf.Error
	err := exchange(args, strings.NewReader(sample), &out)
	if !errors.As(err, &at) || at.Field != "TradingDay" || !strings.Contains(err.Error(), at.Field) || out.Len() != 0 {
		t.Fatal("业务日错误应可定位且不能输出可用结果", err)
	}
}
