package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/pcf"
)

func TestExchange(t *testing.T) {
	args := []string{"-symbol", "509907.SH", "-day", "2025-07-07"}
	var out bytes.Buffer
	input := strings.NewReader(sample)
	if err := exchange(args, input, &out); err == nil || input.Len() != len(sample) {
		t.Fatal("未确认用途时不应读取清单")
	}
	if err := exchange(append(args, "-online"), input, &out); err == nil || input.Len() != len(sample) || out.Len() != 0 {
		t.Fatal("指定在线方式不能替代研究用途确认")
	}
	if err := exchange([]string{"-online", "-research", "-symbol", "159999.SH", "-day", "2025-07-07"}, input, &out); err == nil ||
		input.Len() != len(sample) || out.Len() != 0 {
		t.Fatal("在线请求市场与代码不符时应停止，不可回退到标准输入")
	}
	args = append(args, "-research")
	for _, extra := range [][]string{{"-efunds-url", "https://example.invalid/private"}, {"-online", "-efunds-url", ""}, {"-online", "-efunds-url", "https://example.invalid/private"}} {
		if err := exchange(append(args, extra...), input, &out); err == nil || strings.Contains(err.Error(), "private") ||
			input.Len() != len(sample) || out.Len() != 0 {
			t.Fatal("管理人链接缺少在线选择或不匹配时不得切换到其他来源")
		}
	}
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
