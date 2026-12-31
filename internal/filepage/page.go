// Package filepage 将一次自备文件查询的确定性结果切分为游标页。
package filepage

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// Slice 只接收已成功计算的完整或部分结果。binding 必须包含文件来源、快照、能力和请求，
// identity 返回查询所用目录的实际身份映射。保持既有公告端点的编码和续点格式。
func Slice[T any](r model.Result[T], snapshot string, binding any, identity func(T) any, size int, cursor string) (guanchao.Page[T], error) {
	if size < 0 {
		return guanchao.Page[T]{}, model.ErrInvalidRequest
	}
	total := len(r.Records)
	page := guanchao.Page[T]{Result: r, Info: guanchao.PageInfo{Snapshot: snapshot, Total: &total}}
	if cursor == "" && (size == 0 || size >= total) {
		return page, nil
	}
	hash := sha256.New()
	encoder := json.NewEncoder(hash)
	if err := encoder.Encode(binding); err != nil {
		return guanchao.Page[T]{}, model.ErrInvalidRequest
	}
	for _, record := range r.Records {
		if err := encoder.Encode(identity(record.Value)); err != nil {
			return guanchao.Page[T]{}, model.ErrInvalidRequest
		}
	}
	prefix := fmt.Sprintf("%x.", hash.Sum(nil))
	start := 0
	if cursor != "" {
		raw, ok := strings.CutPrefix(cursor, prefix)
		n, err := strconv.Atoi(raw)
		if !ok || err != nil || n <= 0 || n >= total || strconv.Itoa(n) != raw || size == 0 || n%size != 0 {
			return guanchao.Page[T]{}, model.NewError(model.ErrInvalidRequest, guanchao.ErrCursor)
		}
		start = n
	}
	end := total
	if size < total-start {
		end = start + size
		page.Next = prefix + strconv.Itoa(end)
		// 本页的记录可完整交付，索引整体缺口随末页交付，避免中途丢失后续可用行。
		page.Result.Completeness = model.Complete
		page.Result.Failures = nil
	}
	page.Result.Records = r.Records[start:end:end]
	return page, nil
}
