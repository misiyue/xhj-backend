package v1

import (
	"context"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/redis/go-redis/v9"

	queue "github.com/gzydong/go-chat/api/pb/queue/v1"
	web "github.com/gzydong/go-chat/api/pb/web/v1"
	"github.com/gzydong/go-chat/config"
	"github.com/gzydong/go-chat/internal/entity"
	"github.com/gzydong/go-chat/internal/pkg/core/errorx"
	"github.com/gzydong/go-chat/internal/pkg/jsonutil"
	"github.com/gzydong/go-chat/internal/pkg/jwtutil"
	"github.com/gzydong/go-chat/internal/pkg/logger"
	"github.com/gzydong/go-chat/internal/repository/model"
)

const totpPendingTTL = 5 * time.Minute

func issueWebToken(conf *config.Config, claims entity.WebClaims, ttl time.Duration) (string, int32, error) {
	if conf == nil || conf.Jwt == nil || conf.Jwt.Secret == "" {
		return "", 0, errorx.New(500, "登录配置缺失")
	}
	if ttl <= 0 {
		ttl = time.Duration(conf.Jwt.ExpiresTime) * time.Second
	}
	token, err := jwtutil.NewTokenWithClaims([]byte(conf.Jwt.Secret), claims, func(c *jwt.RegisteredClaims) {
		c.Issuer = entity.JwtIssuerWeb
	}, jwtutil.WithTokenExpiresAt(ttl))
	if err != nil {
		return "", 0, err
	}
	return token, int32(ttl.Seconds()), nil
}

func publishLogin(ctx context.Context, rds *redis.Client, userID int, platform string) {
	if rds == nil {
		return
	}
	payload := queue.UserLoginRequest{
		UserId:   int32(userID),
		Platform: platform,
		LoginAt:  time.Now().Format(time.DateTime),
	}
	if err := rds.Publish(ctx, entity.LoginTopic, jsonutil.Marshal(payload)).Err(); err != nil {
		logger.ErrorWithFields("投递登录消息异常", err, payload)
	}
}

func markTotpCodeUsed(ctx context.Context, rds *redis.Client, uid int, code string) error {
	if rds == nil {
		return errorx.New(500, "验证码服务未就绪")
	}
	ok, err := rds.SetNX(ctx, fmt.Sprintf("im:totp:used:%d:%s", uid, code), 1, 90*time.Second).Result()
	if err != nil {
		return err
	}
	if !ok {
		return errorx.New(400, "验证码已使用，请等待下一个验证码")
	}
	return nil
}

func (a *Auth) sessionFor(user *model.Users, platform string) (*web.Authorize, bool, error) {
	if user == nil || user.Id == 0 {
		return nil, false, errorx.New(404, "用户不存在")
	}
	if user.TotpEnabled == 1 {
		token, expires, err := issueWebToken(a.Config, entity.WebClaims{
			UserId:   int32(user.Id),
			Scope:    entity.WebScopeTotp,
			Platform: platform,
		}, totpPendingTTL)
		if err != nil {
			return nil, true, err
		}
		return &web.Authorize{
			AccessToken: token,
			ExpiresIn:   expires,
			Type:        "Bearer",
			TotpEnabled: 1,
		}, true, nil
	}
	token, expires, err := issueWebToken(a.Config, entity.WebClaims{UserId: int32(user.Id)}, time.Duration(a.Config.Jwt.ExpiresTime)*time.Second)
	if err != nil {
		return nil, false, err
	}
	return &web.Authorize{
		AccessToken: token,
		ExpiresIn:   expires,
		Type:        "Bearer",
	}, false, nil
}
