package tdx

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type entry struct {
	name string
	data []byte
}

func archive(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for i, e := range entries {
		method := zip.Store
		if i%2 == 1 {
			method = zip.Deflate
		}
		file, err := w.CreateHeader(&zip.FileHeader{Name: e.name, Method: method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(e.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func zipped(b []byte) Input {
	in := input(b)
	in.Format = ZIP
	in.Members = []Member{sh, sz, bj}
	return in
}

func TestIndependentMembers(t *testing.T) {
	good := sample(20240229)
	b := archive(t, entry{sh.Name, sample(20240228)}, entry{sz.Name, good})
	b[bytes.Index(b, sample(20240228))+8] ^= 1
	in := zipped(b)
	if r := readTest(t, in, sh, days); r.Completeness != model.Failed || !errors.Is(r.Err(), zip.ErrChecksum) || len(r.Records) != 0 {
		t.Fatalf("成员校验和失败后仍交付了数据 %v", r.Err())
	}
	if r := readTest(t, in, sz, days); r.Err() != nil || len(r.Records) != 1 || r.Records[0].Value.Member != 2 || r.Records[0].Value.Input.ID != sz.ID {
		t.Fatal("其他成员受损或身份串线")
	}
	if r := readTest(t, in, bj, days); r.Completeness != model.NotCovered || len(r.Records) != 0 {
		t.Fatal("未含北交所的包不能视为已覆盖")
	}
	valid := bj
	valid.Name = "vipdoc/" + valid.Name
	in = zipped(archive(t, entry{valid.Name, good}))
	in.Members[2] = valid
	if r := readTest(t, in, bj, days); r.Err() != nil || r.Records[0].Value.Input.ID != bj.ID {
		t.Fatal("vipdoc 子目录定位有误")
	}
	in = zipped(archive(t, entry{sz.Name, append(bytes.Clone(good), good[:16]...)}))
	var loc *Location
	if r := readTest(t, in, sz, days); r.Completeness != model.Partial || !errors.As(r.Err(), &loc) ||
		loc.Member != 2 || loc.Record != 2 || loc.Offset != 32 || !errors.Is(r.Err(), io.ErrUnexpectedEOF) {
		t.Fatal("未定位到解压后第二条记录")
	}
}

func TestInvalidContainers(t *testing.T) {
	good := entry{sz.Name, sample(20240229)}
	broken := archive(t, good)
	broken[bytes.Index(broken, []byte(sz.Name))] = 'b'
	oversized := zipped(nil)
	oversized.Size = maxArchive + 1
	oversized.Reader = forbidden{t}
	dir := archive(t, good)
	binary.LittleEndian.PutUint32(dir[len(dir)-10:], maxDirectory+1)
	for _, tt := range []struct {
		name string
		in   Input
		want error
	}{
		{"空文件", input(nil), ErrEmpty},
		{"空包", zipped(archive(t)), ErrEmpty},
		{"空成员", zipped(archive(t, entry{sz.Name, nil})), ErrEmpty},
		{"错误容器", zipped(good.data), zip.ErrFormat},
		{"残缺目录", zipped(broken[:len(broken)-1]), zip.ErrFormat},
		{"本地头与目录证券不一致", zipped(broken), ErrMember},
		{"错误市场", zipped(archive(t, entry{"sh/lday/sz000008.day", good.data})), ErrMember},
		{"重复成员", zipped(archive(t, good, good)), ErrMember},
		{"未知结构", zipped(archive(t, entry{"sh/minline/sh600003.lc1", good.data})), ErrLayout},
		{"容器过大", oversized, ErrLimit},
		{"目录过大", zipped(dir), ErrLimit},
		{"成员过大", zipped(archive(t, entry{sh.Name, nil}, entry{sz.Name, make([]byte, maxDay+1)})), ErrLimit},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := readTest(t, tt.in, sz, days)
			var loc *Location
			if r.Completeness != model.Failed || !errors.Is(r.Err(), tt.want) || !errors.As(r.Err(), &loc) || loc.Record != 0 {
				t.Fatalf("未按成员报告失败 %v %v", r.Err(), loc)
			}
		})
	}
}

func TestRegistrationRejectsAmbiguity(t *testing.T) {
	for _, edit := range []func(*Input){
		func(in *Input) { in.Version = "" },
		func(in *Input) { in.Layout = "unknown" },
		func(in *Input) { in.Members[0].Name = "sh000008.day" },
		func(in *Input) { in.Members[0].ID.Venue = model.VenueXSHG; in.Members[0].Name = "sh000008.day" },
		func(in *Input) { in.Members[0].ID.Asset = model.AssetIndex },
		func(in *Input) { in.Format = ZIP; in.Members = []Member{sh, sh} },
	} {
		in := input(sample(20240229))
		in.Reader = forbidden{t}
		edit(&in)
		err := Register(guanchao.NewClient(), in)
		if !errors.Is(err, ErrLayout) && !errors.Is(err, ErrMember) {
			t.Fatal("应拒绝身份、布局或市场不明的输入")
		}
	}
}
