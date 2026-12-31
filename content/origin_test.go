package content_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestOrigin(t *testing.T) {
	id := content.ID{Namespace: "local", Value: "A/B", Version: "v1"}
	other := content.ID{Namespace: "local", Value: "A", Version: "B/v1"}
	if id.Key() == other.Key() {
		t.Fatal("复合编号冲突")
	}
	o := content.Origin{ID: id, Publisher: "甲", URL: "https://example.invalid/release?stockCode=000001&announcementId=345"}
	if err := o.Validate(); err != nil {
		t.Fatal(err)
	}
	if ok, err := o.VisibleAt(time.Now()); ok || !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(ok, err)
	}
	for _, link := range []string{"http://example.invalid/", "https://private@example.invalid/", "https://example.invalid/#private", "https://example.invalid/?sig=private", "https://example.invalid/?id=1&id=2", "https://example.invalid/?docId=private"} {
		o.URL = link
		if err := o.Validate(); !errors.Is(err, model.ErrData) || strings.Contains(err.Error(), "private") {
			t.Fatal("应安全拒绝链接")
		}
	}
}
