// 通过公开入口构造证券标识，无须配置数据源。
package main

import (
	"fmt"
	"log"

	"github.com/SisyphusSQ/guanchao-go"
)

func main() {
	id, err := guanchao.NewInstrumentID("CN", "XSHE", "stock", "000001")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(id.Market, id.Venue, id.Asset, id.Code)
}
