package builtin

import (
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2/admission"
)

// 即使最后一条准入路径已移除，历史来源的标识仍不能被其他提供方使用。
var reserved = func() map[string]bool {
	names := map[string]bool{"s05": true}
	for _, d := range admission.Builtin().Entries() {
		names[strings.ToLower(d.Source)] = true
	}
	return names
}()

// ReservedASCII 供客户端检查已验证的 ASCII 标识，不受调用方选用的准入快照影响。
func ReservedASCII(source string) bool {
	return reserved[strings.ToLower(source)]
}

// Reserved 供直接读取入口在解析文件前检查原始输入，沿用完整的大小写折叠规则。
func Reserved(source string) bool {
	for name := range reserved {
		if strings.EqualFold(name, source) {
			return true
		}
	}
	return false
}
