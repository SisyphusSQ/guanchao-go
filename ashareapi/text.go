package ashareapi

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// checkText 只用于已通过整包 UTF-8 校验、且成功解码为字符串的字段。
// encoding/json 会将孤立的 UTF-16 代理项替换为 U+FFFD。原文允许这个字符，
// 仅当遇到它时回查原始转义序列。每个高代理项后必须立即出现低代理项。
func checkText(raw json.RawMessage, text string, size int64) error {
	if strings.ContainsRune(text, utf8.RuneError) {
		high := false
		for i := 0; i < len(raw); i++ {
			var unit uint64
			if raw[i] == '\\' {
				i++
				if raw[i] == 'u' {
					// 已通过 JSON 语法检查，转义后有完整的四个十六进制位。
					unit, _ = strconv.ParseUint(string(raw[i+1:i+5]), 16, 16)
					i += 4
				}
			}
			if high != (0xdc00 <= unit && unit <= 0xdfff) {
				return model.NewError(model.ErrData, content.ErrMediaType)
			}
			high = 0xd800 <= unit && unit <= 0xdbff
		}
	}
	return content.CheckTranscript([]byte(text), size)
}
