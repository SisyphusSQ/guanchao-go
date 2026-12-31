package nbp_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/nbp"
)

func TestFileOnly(t *testing.T) {
	at, _ := model.ParseInstant("2026-02-02T10:00:00+01:00")
	a := `{"data":"2026-01-30","cena":230.40}`
	b := `{"data":"2026-02-02","cena":232.00}`
	for _, tc := range []struct {
		extra string
		want  error
	}{
		{"", model.ErrNotCovered},
		{"," + b + "," + b, guanchao.ErrKeyConflict},
		{`,{"data":"2026-02-02","cena":null}`, model.ErrNotCovered},
		{`,{"data":"2026-02-02","cena":"232.00"}`, model.ErrParse},
		{`,{"data":"2026-02-02","cena":0}`, model.ErrData},
	} {
		r, err := nbp.ReadGold([]byte("["+a+tc.extra+"]"), []model.Date{"2026-01-30", "2026-02-02"}, at)
		if !errors.Is(err, tc.want) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Failures[0].Coverage.Dates.Start != "2026-02-02" || r.Meta.Method != model.MethodFile {
			t.Fatal(r, err)
		}
		v := r.Records[0].Value
		if v.Published != "2026-01-30" || v.Per != "gram" || v.Fineness != 1000 || v.Price.Number.String() != "230.40" || v.Price.Currency != "PLN" || v.Zone != "Europe/Warsaw" {
			t.Fatal(v)
		}
	}
	for _, bad := range []string{"null", `[{"data":"2026-01-01","cena":201,"cc":"USD"}]`, `[{"data":"2026-02-03","cena":231}]`} {
		if _, err := nbp.ReadGold([]byte(bad), []model.Date{"2026-01-30"}, at); err == nil {
			t.Fatal("误收错误文件")
		}
	}
}

func ExampleReadGold() {
	// 合成的字段示例。实际只能传入有使用权的官方资料和真实获取时间。
	at, _ := model.ParseInstant("2026-02-02T10:00:00+01:00")
	r, err := nbp.ReadGold([]byte(`[{"data":"2026-01-30","cena":230.40}]`), []model.Date{"2026-01-30"}, at)
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, row := range r.Records {
		v := row.Value
		fmt.Println("示例 nbp.pl 发布时间精度为日", v.Published, "取得", r.Meta.Collected, v.Price.Number, v.Price.Currency, v.Per)
	}
	// Output: 示例 nbp.pl 发布时间精度为日 2026-01-30 取得 2026-02-02T10:00:00+01:00 230.40 PLN gram
}
