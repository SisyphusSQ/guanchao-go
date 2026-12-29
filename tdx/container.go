package tdx

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"path"
	"strings"
)

var errMissingMember = errors.New("selected daily member not covered")

const (
	maxArchive    = 1 << 30
	maxDirectory  = 4 << 20
	maxDay        = 1 << 20
	maxCompressed = 2 << 20
)

func (in Input) content(ctx context.Context, m Member) ([]byte, error) {
	if in.Size == 0 {
		return nil, ErrEmpty
	}
	if in.Size > maxArchive || (in.Format == Day && in.Size > maxDay) {
		return nil, ErrLimit
	}
	r := io.NewSectionReader(contextReader{ctx, in.Reader}, 0, in.Size)
	if in.Format == Day {
		b := make([]byte, int(in.Size))
		if _, err := io.ReadFull(r, b); err != nil {
			return nil, err
		}
		return b, nil
	}

	header, err := selectedHeader(r, m.Name)
	if err != nil {
		return nil, err
	}
	z, err := zip.NewReader(r, in.Size)
	if err != nil {
		return nil, err
	}
	f, err := selectMember(z, m.Name)
	if err != nil {
		return nil, err
	}
	if !f.Mode().IsRegular() || f.Flags&1 != 0 || f.Method != zip.Store && f.Method != zip.Deflate {
		return nil, ErrLayout
	}
	if f.UncompressedSize64 > maxDay || f.CompressedSize64 > maxCompressed {
		return nil, ErrLimit
	}
	if err := checkLocalName(r, header, f); err != nil {
		return nil, err
	}
	body, err := f.Open()
	if err != nil {
		return nil, err
	}
	b, readErr := io.ReadAll(io.LimitReader(body, maxDay+1))
	if err := errors.Join(readErr, body.Close()); err != nil {
		return nil, err
	}
	if len(b) > maxDay {
		return nil, ErrLimit
	}
	if uint64(len(b)) != f.UncompressedSize64 || crc32.ChecksumIEEE(b) != f.CRC32 {
		return nil, zip.ErrChecksum
	}
	if len(b) == 0 {
		return nil, ErrEmpty
	}
	return b, nil
}

type contextReader struct {
	ctx context.Context
	src io.ReaderAt
}

func (r contextReader) ReadAt(b []byte, offset int64) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.ReadAt(b, offset)
}

// 在 archive/zip 分配条目之前限制目录长度，拒绝分卷、ZIP64 和目录偏移不一致。
// EOCD 长度为 22 字节，最后至多 65535 字节为注释。
func selectedHeader(r *io.SectionReader, name string) ([]byte, error) {
	tail := make([]byte, min(r.Size(), 65535+22))
	if _, err := r.ReadAt(tail, r.Size()-int64(len(tail))); err != nil {
		return nil, err
	}
	i := bytes.LastIndex(tail, []byte("PK\x05\x06"))
	if i < 0 || len(tail)-i < 22 {
		return nil, zip.ErrFormat
	}
	end := tail[i:]
	u16, u32 := binary.LittleEndian.Uint16, binary.LittleEndian.Uint32
	if len(end) != 22+int(u16(end[20:])) || u32(end[4:]) != 0 || u16(end[8:]) != u16(end[10:]) || u16(end[10:]) == 0xffff {
		return nil, ErrLayout
	}
	size, offset := int64(u32(end[12:])), int64(u32(end[16:]))
	if size > maxDirectory {
		return nil, ErrLimit
	}
	if offset+size+int64(len(end)) != r.Size() {
		return nil, zip.ErrFormat
	}
	dir := make([]byte, size)
	if _, err := r.ReadAt(dir, offset); err != nil {
		return nil, err
	}
	// 标准库按条目数的低 16 位比较，且容许声明条目后仍有未解析内容。
	// 这里限定为普通 ZIP，目录长度和实际条目数必须同时吻合。
	var header []byte
	for range u16(end[10:]) {
		length, err := headerLength(dir)
		if err != nil {
			return nil, err
		}
		if string(dir[46:46+int(u16(dir[28:]))]) == name {
			header = dir[:length]
		}
		dir = dir[length:]
	}
	if len(dir) != 0 {
		return nil, zip.ErrFormat
	}
	return header, nil
}

func headerLength(b []byte) (int, error) {
	u16 := binary.LittleEndian.Uint16
	if len(b) < 46 || binary.LittleEndian.Uint32(b) != 0x02014b50 {
		return 0, zip.ErrFormat
	}
	length := 46 + int(u16(b[28:])) + int(u16(b[30:])) + int(u16(b[32:]))
	if length > len(b) {
		return 0, zip.ErrFormat
	}
	return length, nil
}

func selectMember(z *zip.Reader, name string) (*zip.File, error) {
	var selected *zip.File
	hasFile, hasDay := false, false
	for _, f := range z.File {
		if f.FileInfo().IsDir() {
			continue
		}
		hasFile = true
		n := strings.TrimPrefix(f.Name, "vipdoc/")
		for _, v := range []string{"sh", "sz", "bj"} {
			if len(n) == len("sh/lday/sh000000.day") && strings.HasPrefix(n, v+"/lday/"+v) && strings.HasSuffix(n, ".day") && digits.MatchString(n[10:16]) {
				hasDay = true
			}
		}
		if f.Name == name {
			if selected != nil {
				return nil, ErrMember
			}
			selected = f
		} else if strings.EqualFold(path.Base(f.Name), path.Base(name)) {
			return nil, ErrMember
		}
	}
	switch {
	case selected != nil:
		return selected, nil
	case !hasFile:
		return nil, ErrEmpty
	case !hasDay:
		return nil, ErrLayout
	default:
		return nil, errMissingMember
	}
}

// archive/zip 根据中央目录选成员，不检查本地头里的证券名是否相同。
// 只核对将要读取的文件，其余成员的本地头与压缩数据不展开。
func checkLocalName(r io.ReaderAt, header []byte, f *zip.File) error {
	u16, u32 := binary.LittleEndian.Uint16, binary.LittleEndian.Uint32
	if len(header) < 46 {
		return zip.ErrFormat
	}
	n := len(f.Name)
	h := make([]byte, 30+n)
	if _, err := r.ReadAt(h, int64(u32(header[42:]))); err != nil {
		return err
	}
	if u32(h) != 0x04034b50 || u16(h[6:]) != f.Flags || u16(h[8:]) != f.Method || int(u16(h[26:])) != n || string(h[30:]) != f.Name {
		return ErrMember
	}
	return nil
}
