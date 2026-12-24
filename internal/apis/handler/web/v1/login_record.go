package v1

import (
	"context"
	"time"

	"github.com/gzydong/go-chat/internal/pkg/core/middleware"
	"github.com/gzydong/go-chat/internal/pkg/logger"
	"github.com/gzydong/go-chat/internal/pkg/utils"
	"github.com/gzydong/go-chat/internal/repository/repo"
)

func recordUserLogin(ctx context.Context, users *repo.Users, userID int, platform string) {
	if users == nil || userID <= 0 {
		return
	}
	now := time.Now()
	_, err := users.UpdateById(ctx, userID, map[string]any{
		"login_ip":     utils.ClipLoginIP(middleware.ClientIPFromContext(ctx)),
		"login_at":     now,
		"login_device": utils.NormalizeLoginDevice(platform, middleware.UserAgentFromContext(ctx)),
		"updated_at":   now,
	})
	if err != nil {
		logger.Errorf("record user login failed: user_id=%d err=%s", userID, err.Error())
		return
	}
	_ = users.ClearTableCache(ctx, userID)
}
