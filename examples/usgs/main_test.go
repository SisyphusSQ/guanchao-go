package main

import (
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/usgs"
)

// 只对本次明确核实过的版次开放。沿用同一 DOI 不能授权以后的版本。
func TestPermittedEdition(t *testing.T) {
	for _, e := range []usgs.Entry{
		{DOI: "10.3133/mcs2025", RevisedDate: "2025-03-03", Edition: "Version 1.0: January 31, 2025; Version 1.1: February 25, 2025; Version 1.2: March 3, 2025"},
		{DOI: "10.3133/mcs2026", RevisedDate: "2026-05-27", Edition: "Version 1.0: February 2026; Version 1.1: March 2026; Version 1.2: April 2026; Version 1.3: May 2026"},
	} {
		if !permittedEdition(e) {
			t.Errorf("%s 已核实的版本被拒绝", e.DOI)
		}
		next := e
		next.Edition += "; later revision"
		if permittedEdition(next) {
			t.Errorf("%s 意外授权了新版本", e.DOI)
		}
		next = e
		next.RevisedDate = ""
		if permittedEdition(next) {
			t.Errorf("%s 未带修订日期仍获准", e.DOI)
		}
	}
}
