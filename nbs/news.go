package nbs

import (
	"context"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

// NewsQuery 读取国家统计局网站当前「数据发布」栏目中的自有发布索引。
type NewsQuery struct{}

// Bulletin 是一条发布索引，保留栏目、原站 docId、标题和出处。
// Source 是原站的来源字段，可能为空。PubDate、PubTime 保留时间原文，
// Published 只承诺上海日期。来源未给出版本和更新时刻，不含正文或摘要。
type Bulletin struct {
	ID, Channel, Source string
	Title, Link         string
	PubDate, PubTime    string
	Published           model.Publication
}

func (b Bulletin) key() (model.Date, string) { return b.Published.Day, b.ID }

var newsEndpoint = guanchao.NewEndpoint[NewsQuery, Bulletin]("news.statistical_releases", func(NewsQuery) (guanchao.Scope, error) {
	return scope, nil
})

// NewsEndpoint 查询本期订阅中的统计新闻。按发布日期、编号排列，同日不推断先后。
// 通过 NewsChanges 在单份完整结果内分页，跨次订阅只核对仍有交叠的窗口。
func NewsEndpoint() *guanchao.Endpoint[NewsQuery, Bulletin] {
	ep := *newsEndpoint
	return &ep
}

func fetchNews(ctx context.Context, _ NewsQuery, cursor string) (guanchao.Page[Bulletin], error) {
	var page guanchao.Page[Bulletin]
	rows, err := readFeed(ctx, cursor, &page.Result.Meta)
	if err != nil {
		return page, err
	}
	err = decode(ctx, rows, item.news, &page.Result)
	return page, err
}

func (v item) news() (Bulletin, error) {
	pub, err := v.publication()
	if err == model.ErrNotCovered {
		// 栏目中明确标为其他来源的转载不在产品内，不输出其标题或链接。
		return Bulletin{}, nil
	}
	if err != nil {
		return Bulletin{}, err
	}
	if strings.TrimSpace(v.Title) == "" {
		return Bulletin{}, model.ErrData
	}
	return Bulletin{ID: v.ID, Channel: v.Channel, Source: v.Source, Title: v.Title, Link: v.Link,
		PubDate: v.PubDate, PubTime: v.PubTime, Published: pub}, nil
}
