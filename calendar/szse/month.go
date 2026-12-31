package szse

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strconv"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// object 拒绝重名键。标准库直接解码到结构体会合并重复键并忽略大小写。
func object(b []byte) (map[string]json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil, ErrFormat
	}
	fields := make(map[string]json.RawMessage)
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return nil, ErrFormat
		}
		name, ok := k.(string)
		if !ok || fields[name] != nil {
			return nil, ErrFormat
		}
		var raw json.RawMessage
		if err := d.Decode(&raw); err != nil {
			return nil, ErrFormat
		}
		fields[name] = raw
	}
	if t, err := d.Token(); err != nil || t != json.Delim('}') || len(bytes.TrimSpace(b[d.InputOffset():])) != 0 {
		return nil, ErrFormat
	}
	return fields, nil
}

func (r *Result) month(index int, b []byte, dates model.DateRange, noteField string) error {
	root, err := object(b)
	if err != nil {
		return ErrFormat
	}
	data := root["data"]
	delete(root, "data")
	header := make(map[string]string, len(root))
	for k, v := range root {
		header[k] = string(v)
	}
	r.Headers[index-1] = header
	d := json.NewDecoder(bytes.NewReader(data))
	if t, err := d.Token(); err != nil || t != json.Delim('[') {
		return ErrFormat
	}
	count := 0
	for n := 1; d.More(); n++ {
		if n > 128 {
			return ErrLimit
		}
		var raw json.RawMessage
		if err := d.Decode(&raw); err != nil {
			return ErrFormat
		}
		row := Row{File: index, Number: n, Raw: string(raw)}
		field, cause := decodeRow(&row, raw, dates, noteField)
		r.Rows = append(r.Rows, row)
		count++
		if cause != nil {
			r.Issues = append(r.Issues, &Location{File: index, Number: n, Date: row.Date, Field: field, cause: cause})
		}
	}
	if field, cause := scopeFields(root, dates); cause != nil {
		return &Location{File: index, Field: field, cause: cause}
	}
	// 仅对字面含义明确的完整性声明做一致性核对。未知响应码、游标或
	// 分页约定不能靠日期行数齐全当作单个完整文件。所有控制值留在 Headers。
	for _, key := range slices.Sorted(maps.Keys(header)) {
		var want string
		switch key {
		case "market", "venue", "month":
			continue
		case "total":
			want = strconv.Itoa(count)
		case "hasMore":
			want = "false"
		case "complete":
			want = "true"
		default:
			return &Location{File: index, Field: "envelope", cause: ErrIncomplete}
		}
		if header[key] != want {
			return &Location{File: index, Field: key, cause: ErrIncomplete}
		}
	}
	return nil
}

func scopeFields(fields map[string]json.RawMessage, dates model.DateRange) (string, error) {
	for _, v := range []struct{ key, value string }{
		{"market", string(model.MarketCN)}, {"venue", string(model.VenueXSHE)}, {"month", string(dates.Start[:7])},
	} {
		if raw, ok := fields[v.key]; ok {
			var actual string
			if json.Unmarshal(raw, &actual) != nil || actual != v.value {
				if v.key == "month" {
					return v.key, ErrMonth
				}
				return v.key, ErrFormat
			}
		}
	}
	return "", nil
}

func decodeRow(row *Row, b []byte, dates model.DateRange, noteField string) (string, error) {
	fields, err := object(b)
	if err != nil {
		return "row", err
	}
	flag := fields["jybz"]
	row.Flag = string(flag)
	if len(flag) > 0 && flag[0] == '"' {
		if err := json.Unmarshal(flag, &row.Flag); err != nil {
			return "jybz", ErrFlag
		}
	}
	if err := json.Unmarshal(fields["jyrq"], &row.Date); err != nil {
		return "jyrq", model.ErrInvalidTime
	}
	if !dates.Contains(row.Date) {
		return "jyrq", ErrMonth
	}
	if field, cause := scopeFields(fields, dates); cause != nil {
		return field, cause
	}
	// 仅映射持有人确认的说明列。zrxh 等附加字段原样保留，不作为交易标志。
	if note, ok := fields[noteField]; noteField != "" && ok {
		if err := json.Unmarshal(note, &row.Reason); err != nil {
			return "note", ErrFormat
		}
	}
	switch row.Flag {
	case "1":
		row.Status = calendar.Open
	case "0":
		row.Status = calendar.Closed
	default:
		return "jybz", ErrFlag
	}
	return "", nil
}
