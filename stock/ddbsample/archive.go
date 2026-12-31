package ddbsample

import (
	"archive/zip"
	"crypto/sha256"
	"fmt"
	"io"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// 本教材只有一个已复核版本。固定目录覆盖成员名、位置、长度和 CRC。
// 更新文件需重新核对公开条件及格式，不能自动退回整包下载。
type archive struct {
	size, tail int64
	digest     string
}

var tutorial = archive{
	size: 85_801_484, tail: 353_311,
	digest: "eba85651eb178f22a7588666041c371352e4160fbc270ef97a8148b1e78b861f",
}

const memberLimit = 4 << 20

type fragment struct {
	offset int64
	data   []byte
}

// zip.Reader 只在这三个片段中定位。仅在取得指定条目的 DataOffset 时
// 允许另取该成员的本地头。其他缺块均报错，禁止按未核查的位置继续取数。
type fragments struct {
	directory, header, body fragment
	readHeader              func(offset, size int64) ([]byte, error)
}

func (s *fragments) ReadAt(b []byte, off int64) (int, error) {
	for _, part := range []fragment{s.directory, s.header, s.body} {
		start := off - part.offset
		if start >= 0 && start+int64(len(b)) <= int64(len(part.data)) {
			return copy(b, part.data[start:]), nil
		}
	}
	if s.readHeader == nil || len(b) > 64<<10 {
		return 0, io.ErrUnexpectedEOF
	}
	data, err := s.readHeader(off, int64(len(b)))
	s.readHeader = nil
	if err != nil {
		return 0, err
	}
	s.header = fragment{off, data}
	return copy(b, data), nil
}

func (a archive) extract(name string, read func(offset, size int64) ([]byte, error)) ([]byte, error) {
	begin := a.size - a.tail
	tail, err := read(begin, a.tail)
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(tail)) != a.digest {
		return nil, model.ErrProtocol
	}
	src := &fragments{directory: fragment{begin, tail}}
	z, err := zip.NewReader(src, a.size)
	if err != nil {
		return nil, model.ErrProtocol
	}
	var file *zip.File
	for _, f := range z.File {
		if f.Name == name {
			if file != nil {
				return nil, model.ErrProtocol
			}
			file = f
		}
	}
	if file == nil {
		return nil, model.ErrNotCovered
	}
	if file.CompressedSize64 > memberLimit || file.UncompressedSize64 > memberLimit {
		return nil, model.ErrProtocol
	}
	src.readHeader = read
	offset, err := file.DataOffset()
	src.readHeader = nil
	if err != nil {
		if err == zip.ErrFormat {
			return nil, model.ErrProtocol
		}
		return nil, err
	}
	size := int64(file.CompressedSize64)
	// ZIP32 可能附带数据描述符，包含可选签名及 CRC。
	if file.Flags&8 != 0 {
		size += 16
	}
	body, err := read(offset, size)
	if err != nil {
		return nil, err
	}
	src.body = fragment{offset, body}
	r, err := file.Open()
	if err != nil {
		return nil, model.ErrProtocol
	}
	defer r.Close()
	// 读到 EOF 才会触发 archive/zip 的长度和 CRC 核对。
	data, err := io.ReadAll(io.LimitReader(r, memberLimit+1))
	if err != nil || uint64(len(data)) != file.UncompressedSize64 {
		return nil, model.ErrProtocol
	}
	return data, nil
}
