package table

import (
	"archive/zip"
	"bytes"
	"errors"
	"hash/crc32"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type archive map[string]*zip.File

func openArchive(b []byte) (archive, error) {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, err
	}
	if len(z.File) > 4096 {
		return nil, ErrLimit
	}
	files := make(archive, len(z.File))
	for _, f := range z.File {
		if _, exists := files[f.Name]; exists {
			return nil, ErrMember
		}
		files[f.Name] = f
	}
	return files, nil
}

// expand 同时核对目录声明、实际字节和校验值。不在 CRC 确认前交付任何记录。
func (p *parser) expand(z archive, name string) ([]byte, error) {
	f := z[name]
	if f == nil || !f.Mode().IsRegular() {
		return nil, ErrMember
	}
	if f.Flags&1 != 0 {
		return nil, model.ErrUnsupported
	}
	if f.UncompressedSize64 > uint64(p.remaining) {
		return nil, ErrLimit
	}
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	b, readErr := bounded(r, p.remaining)
	if err := errors.Join(readErr, r.Close()); err != nil {
		return nil, err
	}
	if uint64(len(b)) != f.UncompressedSize64 || crc32.ChecksumIEEE(b) != f.CRC32 {
		return nil, zip.ErrChecksum
	}
	p.remaining -= int64(len(b))
	return b, nil
}
