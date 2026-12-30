package content

import (
	"bytes"
	"regexp"
	"strconv"
)

// 仅核对 PDF 容器结构，不展开压缩数据、执行脚本或解析页面内容。
// 交叉引用表和交叉引用流分别按 ISO 32000-1 第 7.5 节核对。
var (
	pdfHeader  = regexp.MustCompile(`^%PDF-(?:1\.[0-7]|2\.0)[\r\n]`)
	pdfRoot    = regexp.MustCompile(`/Root\s+([0-9]+)\s+([0-9]+)\s+R\b`)
	pdfSize    = regexp.MustCompile(`/Size\s+([0-9]+)\b`)
	pdfCatalog = regexp.MustCompile(`/Type\s*/Catalog\b`)
	pdfPrev    = regexp.MustCompile(`/Prev\s+([0-9]+)\b`)
	pdfXRef    = regexp.MustCompile(`/Type\s*/XRef\b`)
	pdfWidth   = regexp.MustCompile(`/W\s*\[\s*[0-9]+\s+[0-9]+\s+[0-9]+\s*\]`)
	pdfLength  = regexp.MustCompile(`/Length\s+([0-9]+)\b`)
)

func validPDF(data []byte) bool {
	if !pdfHeader.Match(data) {
		return false
	}
	body, ok := bytes.CutSuffix(bytes.TrimRight(data, pdfSpace), []byte("%%EOF"))
	if !ok {
		return false
	}
	i := bytes.LastIndex(body, []byte("startxref"))
	if i < 0 {
		return false
	}
	offset := number(bytes.Trim(body[i+len("startxref"):], pdfSpace))
	if offset <= 0 || offset >= i {
		return false
	}
	block := body[offset:i]
	if table, ok := bytes.CutPrefix(block, []byte("xref")); ok {
		return validTable(body[:i], table, offset)
	}
	first, ok := readXRefStream(block)
	if !ok || first.root >= first.size {
		return false
	}
	if len(first.rest) == 0 {
		// 普通增量流的 Prev 只能指向更早的字节。线性化首页缺少末段时，
		// 即使文件尾还在，也不能退回单流路径。
		if header := linearHeader.FindSubmatch(data[:offset]); header != nil && linearVersion.Match(header[1]) {
			return false
		}
		if p := pdfPrev.FindSubmatch(first.dict); p != nil {
			at := number(p[1])
			return at > 0 && at < offset
		}
		return true
	}
	return validLinearized(data, offset, i, first)
}

const pdfSpace = "\x00\t\n\f\r "

// number 只接收十进制非负整数。溢出或非法字段统一标记为 -1。
func number(field []byte) int {
	if len(field) == 0 || field[0] < '0' || field[0] > '9' {
		return -1
	}
	v, err := strconv.Atoi(string(field))
	if err != nil {
		return -1
	}
	return v
}

// xref 的条目及对象起始声明使用空白分隔。读取失败不分配来源声称的对象数。
type tokens []byte

func (t *tokens) next() []byte {
	b := bytes.TrimLeft(*t, pdfSpace)
	i := bytes.IndexAny(b, pdfSpace+"<[/(")
	if i < 0 {
		i = len(b)
	}
	*t = b[i:]
	return b[:i]
}

func (t *tokens) object(id, gen int) bool {
	return id > 0 && gen >= 0 && number(t.next()) == id && number(t.next()) == gen && string(t.next()) == "obj"
}

// 逐个核对末次交叉引用表中的在用对象。即使文件头尾尚存，内部截短也会破坏偏移。
func validTable(body, block []byte, offset int) bool {
	table, trailer, ok := bytes.Cut(block, []byte("trailer"))
	if !ok {
		return false
	}
	trailer = bytes.Trim(trailer, pdfSpace)
	if !bytes.HasPrefix(trailer, []byte("<<")) || !bytes.HasSuffix(trailer, []byte(">>")) {
		return false
	}
	root, sz := pdfRoot.FindSubmatch(trailer), pdfSize.FindSubmatch(trailer)
	if root == nil || sz == nil {
		return false
	}
	id, gen, size := number(root[1]), number(root[2]), number(sz[1])
	if id < 1 || gen < 0 || id >= size {
		return false
	}
	// 增量或线性化文件允许根对象由先前的引用表给出。
	previous := false
	if prev := pdfPrev.FindSubmatch(trailer); prev != nil {
		at := number(prev[1])
		if at <= 0 || at >= len(body) || at == offset {
			return false
		}
		previous = true
	}
	rootFound := false
	entries := tokens(table)
	active := 0
	for len(bytes.TrimLeft(entries, pdfSpace)) > 0 {
		first, count := number(entries.next()), number(entries.next())
		if first < 0 || count < 1 || count > size-first {
			return false
		}
		for n := range count {
			at, g := number(entries.next()), number(entries.next())
			if at < 0 || g < 0 {
				return false
			}
			switch string(entries.next()) {
			case "f":
				if first+n == id {
					return false
				}
			case "n":
				if at >= len(body) || body[at] < '0' || body[at] > '9' {
					return false
				}
				obj := tokens(body[at:])
				if !obj.object(first+n, g) {
					return false
				}
				active++
				if first+n == id {
					dict, _, ok := bytes.Cut(obj, []byte("endobj"))
					if rootFound || g != gen || !ok || !pdfCatalog.Match(dict) {
						return false
					}
					rootFound = true
				}
			default:
				return false
			}
		}
	}
	return active > 0 && (rootFound || previous) && bytes.Count(body, []byte("endobj")) >= active
}

type xrefStream struct {
	object, size, root, generation int
	dict, rest                     []byte
}

// 对交叉引用流检查字典和流边界，不解码对象流或校验其中的每个对象。
func readXRefStream(block []byte) (xrefStream, bool) {
	t := tokens(block)
	objID := number(t.next())
	if objID < 1 || number(t.next()) < 0 || string(t.next()) != "obj" {
		return xrefStream{}, false
	}
	dict, stream, ok := bytes.Cut(t, []byte("stream"))
	dict = bytes.Trim(dict, pdfSpace)
	if !ok || !bytes.HasPrefix(dict, []byte("<<")) || !bytes.HasSuffix(dict, []byte(">>")) ||
		!pdfXRef.Match(dict) || !pdfWidth.Match(dict) {
		return xrefStream{}, false
	}
	root, sz, length := pdfRoot.FindSubmatch(dict), pdfSize.FindSubmatch(dict), pdfLength.FindSubmatch(dict)
	if root == nil || sz == nil || length == nil {
		return xrefStream{}, false
	}
	id, size := number(root[1]), number(sz[1])
	if id <= 0 || number(root[2]) < 0 || objID >= size || objID == id {
		return xrefStream{}, false
	}
	stream = bytes.TrimPrefix(stream, []byte("\r"))
	stream, ok = bytes.CutPrefix(stream, []byte("\n"))
	n := number(length[1])
	if !ok || n <= 0 || n > len(stream) {
		return xrefStream{}, false
	}
	// 二进制流末尾可以是零字节，不可把少计的字节当作 PDF 空白略过。
	rest := bytes.TrimPrefix(stream[n:], []byte("\r"))
	rest = bytes.TrimPrefix(rest, []byte("\n"))
	if !bytes.HasPrefix(rest, []byte("endstream")) {
		return xrefStream{}, false
	}
	tail := tokens(rest)
	if string(tail.next()) != "endstream" || string(tail.next()) != "endobj" {
		return xrefStream{}, false
	}
	return xrefStream{object: objID, size: size, root: id, generation: number(root[2]), dict: dict, rest: bytes.TrimLeft(tail, pdfSpace)}, true
}

var (
	linearHeader  = regexp.MustCompile(`^%PDF-(?:1\.[5-7]|2\.0)\s+(?:%[^\r\n]*\s+)*[1-9][0-9]*\s+0\s+obj\s*(<<[^<>]*>>)\s*endobj\s*$`)
	linearVersion = regexp.MustCompile(`/Linearized\s+1(?:\.0+)?(?:\s|/)`)
	linearLength  = regexp.MustCompile(`/L\s+([0-9]+)\b`)
	linearMain    = regexp.MustCompile(`/T\s+([0-9]+)\b`)
)

// validLinearized 仅接受 ISO 32000-1 附录 F 中带首页结束标记的双引用流布局。
// 末尾 startxref 指回首页，首页 Prev 再指向末段。末段的 Size 不计首页对象，
// 故其 Root 需与首页一致并按首页总大小校验。不跟随其他增量链。
func validLinearized(data []byte, offset, end int, first xrefStream) bool {
	header := linearHeader.FindSubmatch(data[:offset])
	if header == nil || !linearVersion.Match(header[1]) {
		return false
	}
	field := func(p *regexp.Regexp, dict []byte) int {
		m := p.FindAllSubmatch(dict, 2)
		if len(m) != 1 {
			return -1
		}
		return number(m[0][1])
	}
	prev := field(pdfPrev, first.dict)
	at := field(linearMain, header[1])
	// 部分生成器的 T 指向紧邻末段对象前的一个空白字符。
	if field(linearLength, header[1]) != len(data) || prev <= end-len(first.rest) || prev >= end || data[prev] < '0' || data[prev] > '9' ||
		at != prev && (at != prev-1 || !bytes.ContainsAny(data[at:prev], pdfSpace)) {
		return false
	}
	trailer := tokens(data[end-len(first.rest) : prev])
	if string(trailer.next()) != "startxref" || string(trailer.next()) != "0" || string(trailer.next()) != "%%EOF" || len(bytes.Trim(trailer, pdfSpace)) == 0 {
		return false
	}
	main, ok := readXRefStream(data[prev:end])
	return ok && len(main.rest) == 0 && main.size <= first.size && main.object != first.object &&
		main.root == first.root && main.generation == first.generation && !pdfPrev.Match(main.dict)
}
