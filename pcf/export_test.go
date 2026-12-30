package pcf

// NewExchangeClientForTest 只在测试时允许用内存传输替代交易所连接。
var NewExchangeClientForTest = newExchangeClient

var NewEFundsClientForTest = newEFundsClient
