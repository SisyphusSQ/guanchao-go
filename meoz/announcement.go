package meoz

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// CompanyAnnouncements 是历史库单日公告索引，不含源头实时公告、正文或附件。
const CompanyAnnouncements Product = "finance_announcement"

// Announcement 保存单日保留记录，不按六位原码推断场所。
// EventDate 保留源头文字，Day 仅表示筛选日。HasLink 不披露可能带签名的地址。
// 来源未提供稳定公告编号和精确修订时点，不能据此推进 disclosure.Changes 的续点。
type Announcement struct {
	HistoryPosition
	Symbol, EventDate string
	Day               model.Date
	Title, Category   string
	HasLink           bool
}

var announcements = historyProduct[Announcement]{
	product: CompanyAnnouncements,
	fields:  "symbol,event_date,title,announcement_type,content_url",
	decode:  decodeAnnouncement,
}

var announcementEndpoint = guanchao.NewEndpoint[HistoryQuery, Announcement]("disclosure.reported_day", HistoryQuery.scope)

// AnnouncementEndpoint 读取指定日保留的全部版本，不按标题合并。
// Complete 只表示按该次原报总数读到尾页，不能证明交易所全市场覆盖或时点可知。
func AnnouncementEndpoint() *guanchao.Endpoint[HistoryQuery, Announcement] {
	ep := *announcementEndpoint
	return &ep
}

// ReadAnnouncements 离线读取获权的同日、全证券、version=all 响应。
// 页序从偏移零开始，允许默认六列或在线端点的五列。忽略摘要和链接原文。
func ReadAnnouncements(ctx context.Context, q HistoryQuery, pages ...HistoryPage) (model.Result[Announcement], error) {
	return announcements.read(ctx, q, pages)
}

func decodeAnnouncement(r historyRow) (Announcement, error) {
	v := Announcement{HistoryPosition: r.HistoryPosition, Day: r.day, Symbol: r.symbol(), EventDate: r.text("event_date"),
		Title: r.text("title"), Category: r.text("announcement_type")}
	if v.Symbol == "" || v.Title == "" || v.Category == "" {
		return Announcement{}, model.ErrData
	}
	if !announcementDay(v.EventDate, r.day) {
		return Announcement{}, model.ErrInvalidTime
	}
	var link *string
	if json.Unmarshal(r.get("content_url"), &link) != nil {
		return Announcement{}, model.ErrData
	}
	v.HasLink = link != nil && strings.TrimSpace(*link) != ""
	return v, nil
}

// 即便有时间也只核对原文日历日，不猜测时区或首发精度。
func announcementDay(raw string, day model.Date) bool {
	if raw == string(day) || raw == strings.ReplaceAll(string(day), "-", "") {
		return true
	}
	if !strings.HasPrefix(raw, string(day)) {
		return false
	}
	_, err := time.Parse(time.DateTime, raw)
	if err == nil {
		return true
	}
	_, err = time.Parse(time.RFC3339Nano, raw)
	return err == nil
}
