// 只读内存中的自编资料。五项 ChinaData 在线候选均暂停。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/SisyphusSQ/guanchao-go/v2/chinadata"
	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func main() {
	// 数字与取得时刻都是合成样例。实用时须有原件使用权和确切的取得记录。
	body := []byte(`{"success":true,"data":{
      "id":"china-new-rmb-loans","slug":"china-new-rmb-loans",
      "title":"Synthetic new RMB loans","source":"People's Bank of China",
      "unit":"100 Million CNY","frequency":"monthly","isComparison":false,
      "description":"Synthetic fixture only",
      "data":[{"date":"2025-09","value":1.25},{"date":"2025-10","value":-0.01},
              {"date":"2025-11","value":null}]
    }}`)
	obtained, err := model.ParseInstant("2025-12-18T07:00:00+08:00")
	if err != nil {
		log.Fatal(err)
	}
	months := []string{"2025-09", "2025-10", "2025-11"}
	r, err := chinadata.ReadMonthly(context.Background(), body, chinadata.NewRMBLoans, months, obtained)
	fmt.Println("自编资料，未联网。取得时刻", r.Meta.Collected, "首次发布及修订时刻未知")
	for _, record := range r.Records {
		v := record.Value
		if v.Reported.Number == nil {
			fmt.Println(v.Month, "原值为空")
			continue
		}
		yuan, e := v.Reported.Convert(model.UnitCurrency, nil)
		if e != nil {
			log.Fatal(e)
		}
		fmt.Printf("%s %s 至 %s，原报 %s %s，人民币 %s 元，整理方按累计值差分 %t\n",
			v.Zone, v.Period.Start, v.Period.End, v.Reported.Number, v.RawUnit, yuan.Normalized.Number, v.FromYTD)
	}
	for _, f := range r.Failures {
		fmt.Println("缺口", f.Object, f.Coverage.Dates, f.Err)
	}
	if err != nil && !(errors.Is(err, model.ErrPartial) && len(r.Failures) == 1 && errors.Is(err, macro.ErrMissingValue)) {
		log.Fatal(err)
	}
}
