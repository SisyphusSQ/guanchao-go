// 通过公开入口构造证券标识并完成 JSON 往返，无须配置数据源。
package main

import (
	"encoding/json"
	"fmt"
	"log"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/model"
)

func main() {
	id, err := guanchao.NewInstrumentID(model.MarketCN, model.VenueXSHE, model.AssetStock, "000001")
	if err != nil {
		log.Fatal(err)
	}
	data, err := json.Marshal(id)
	if err != nil {
		log.Fatal(err)
	}
	var decoded model.InstrumentID
	if err := json.Unmarshal(data, &decoded); err != nil {
		log.Fatal(err)
	}
	if decoded != id {
		log.Fatal("instrument ID changed during JSON round trip")
	}
	fmt.Println(decoded.Market, decoded.Venue, decoded.Asset, decoded.Code)
}
