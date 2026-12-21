package cron

import (
	"context"
	"log/slog"
	"time"

	"github.com/gzydong/go-chat/internal/entity"
	"github.com/gzydong/go-chat/internal/logic"
	"github.com/gzydong/go-chat/internal/pkg/core/crontab"
	"github.com/gzydong/go-chat/internal/pkg/jsonutil"
	"github.com/gzydong/go-chat/internal/repository/model"
	"github.com/gzydong/go-chat/internal/repository/repo"
)

var _ crontab.ICrontab = (*NewsPublishNotify)(nil)

// NewsPublishNotify 每分钟扫描刚结束的一分钟内新发布的资讯，按分类推送给在线用户。
type NewsPublishNotify struct {
	AppNewsRepo *repo.AppNews
	PushMessage *logic.PushMessage
}

func (c *NewsPublishNotify) Name() string {
	return "news.publish.notify"
}

func (c *NewsPublishNotify) Spec() string {
	return "* * * * *"
}

func (c *NewsPublishNotify) Enable() bool {
	return true
}

func (c *NewsPublishNotify) Do(ctx context.Context) error {
	end := time.Now().Truncate(time.Minute)
	start := end.Add(-time.Minute)

	rows, err := c.AppNewsRepo.ListPublishedBetween(ctx, start, end)
	if err != nil {
		return err
	}

	items := latestPublishedByCategory(rows)
	if len(items) == 0 {
		return nil
	}

	for _, item := range items {
		payload := entity.SubEventNewsPublishPayload{
			CategoryId: item.CategoryId,
			Title:      item.Title,
		}
		if err := c.PushMessage.Push(ctx, entity.ImTopicChat, &entity.SubscribeMessage{
			Event:   entity.SubEventNewsPublish,
			Payload: jsonutil.Encode(payload),
		}); err != nil {
			slog.Error("news publish notify push failed", "category_id", item.CategoryId, "error", err)
			return err
		}
	}

	slog.Info("news publish notify pushed", "count", len(items), "start", start, "end", end)
	return nil
}

// latestPublishedByCategory 按 category_id 保留最新一条。rows 需已按 publish_time、id 倒序。
func latestPublishedByCategory(rows []*model.AppNews) []*model.AppNews {
	seen := make(map[int]struct{}, len(rows))
	out := make([]*model.AppNews, 0)
	for _, row := range rows {
		if row == nil {
			continue
		}
		if _, ok := seen[row.CategoryId]; ok {
			continue
		}
		seen[row.CategoryId] = struct{}{}
		out = append(out, row)
	}
	return out
}
