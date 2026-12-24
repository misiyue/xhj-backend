package v1

import (
	"context"
	"fmt"
	"strings"
	"time"

	web "github.com/gzydong/go-chat/api/pb/web/v1"
	"github.com/gzydong/go-chat/internal/entity"
	"github.com/gzydong/go-chat/internal/pkg/core/errorx"
	"github.com/gzydong/go-chat/internal/pkg/core/middleware"
	"github.com/gzydong/go-chat/internal/pkg/jwtutil"
	"github.com/gzydong/go-chat/internal/pkg/totp"
	"github.com/gzydong/go-chat/internal/repository/cache"
	"github.com/gzydong/go-chat/internal/repository/model"
)

const totpSetupTTL = 10 * time.Minute

func (u *User) totpConfig(requireEnabled bool) (totp.Config, error) {
	if u.Config == nil || u.Config.Totp == nil {
		return totp.Config{}, errorx.New(400, "谷歌验证器未启用")
	}
	if requireEnabled && !u.Config.Totp.Enabled {
		return totp.Config{}, errorx.New(400, "谷歌验证器未启用")
	}
	cfg := totp.Config{
		Issuer:        u.Config.Totp.Issuer,
		Skew:          u.Config.Totp.Skew,
		EncryptKey:    strings.TrimSpace(u.Config.Totp.EncryptKey),
		RecoveryCount: u.Config.Totp.RecoveryCount,
	}
	if cfg.EncryptKey == "" {
		return cfg, errorx.New(500, "未配置 totp.encryptKey")
	}
	return cfg, nil
}

func (u *User) currentUser(ctx context.Context) (*model.Users, error) {
	session, err := middleware.FormContext[entity.WebClaims](ctx)
	if err != nil || session.UserId == 0 {
		return nil, errorx.New(401, "未授权")
	}
	if session.TotpPending() {
		return nil, errorx.New(403, "请先完成谷歌验证")
	}
	user, err := u.UsersRepo.FindById(ctx, int(session.UserId))
	if err != nil || user == nil || user.Id == 0 {
		return nil, errorx.New(404, "用户不存在")
	}
	return user, nil
}

// TotpOpen 开启谷歌验证器。不传验证码时返回待绑定密钥，传入正确动态码后才写入绑定。
func (u *User) TotpOpen(ctx context.Context, in *web.UserTotpOpenRequest) (*web.UserTotpOpenResponse, error) {
	cfg, err := u.totpConfig(true)
	if err != nil {
		return nil, err
	}
	user, err := u.currentUser(ctx)
	if err != nil {
		return nil, err
	}
	if user.TotpEnabled == 1 {
		return nil, errorx.New(400, "已开启谷歌验证器")
	}

	code := strings.TrimSpace(in.GetCode())
	if code == "" {
		secret, otpauthURL, genErr := totp.Generate(cfg, totpAccount(user))
		if genErr != nil {
			return nil, genErr
		}
		stored, encErr := totp.Encrypt(cfg, secret)
		if encErr != nil {
			return nil, encErr
		}
		if err = u.Redis.Set(ctx, totpSetupKey(user.Id), stored, totpSetupTTL).Err(); err != nil {
			return nil, err
		}
		return &web.UserTotpOpenResponse{
			Secret:     secret,
			OtpauthUrl: otpauthURL,
		}, nil
	}
	if len(code) != 6 {
		return nil, errorx.New(400, "请输入 6 位谷歌验证码")
	}
	stored, err := u.Redis.Get(ctx, totpSetupKey(user.Id)).Result()
	if err != nil || stored == "" {
		return nil, errorx.New(400, "绑定已过期，请重新获取密钥")
	}
	secret, err := totp.Decrypt(cfg, stored)
	if err != nil {
		return nil, errorx.New(400, "绑定已过期，请重新获取密钥")
	}
	if !totp.Validate(cfg, code, secret) {
		return nil, errorx.New(400, "谷歌验证码错误")
	}
	if err = markTotpCodeUsed(ctx, u.Redis, user.Id, code); err != nil {
		return nil, err
	}
	plainCodes, packedCodes, err := totp.NewRecoveryCodes(cfg)
	if err != nil {
		return nil, err
	}
	encrypted, err := totp.Encrypt(cfg, secret)
	if err != nil {
		return nil, err
	}
	if err = u.UsersRepo.Db.WithContext(ctx).Model(&model.Users{}).Where("id = ?", user.Id).Updates(map[string]any{
		"totp_secret":       encrypted,
		"totp_enabled":      1,
		"totp_confirmed_at": uint64(time.Now().Unix()),
		"recovery_codes":    packedCodes,
	}).Error; err != nil {
		return nil, err
	}
	_ = u.Redis.Del(ctx, totpSetupKey(user.Id)).Err()
	_ = u.UsersRepo.ClearTableCache(ctx, user.Id)
	return &web.UserTotpOpenResponse{
		TotpEnabled:   1,
		RecoveryCodes: plainCodes,
	}, nil
}

// TotpClose 关闭谷歌验证器。必须校验当前动态码，并清除密钥、绑定状态和恢复代码。
func (u *User) TotpClose(ctx context.Context, in *web.UserTotpCloseRequest) (*web.UserTotpCloseResponse, error) {
	cfg, err := u.totpConfig(false)
	if err != nil {
		return nil, err
	}
	user, err := u.currentUser(ctx)
	if err != nil {
		return nil, err
	}
	if user.TotpEnabled != 1 || user.TotpSecret == "" {
		return nil, errorx.New(400, "尚未开启谷歌验证器")
	}
	code := strings.TrimSpace(in.GetCode())
	if len(code) != 6 {
		return nil, errorx.New(400, "请输入 6 位谷歌验证码")
	}
	secret, err := totp.Decrypt(cfg, user.TotpSecret)
	if err != nil {
		return nil, err
	}
	if !totp.Validate(cfg, code, secret) {
		return nil, errorx.New(400, "谷歌验证码错误")
	}
	if err = markTotpCodeUsed(ctx, u.Redis, user.Id, code); err != nil {
		return nil, err
	}
	if err = u.UsersRepo.Db.WithContext(ctx).Model(&model.Users{}).Where("id = ?", user.Id).Updates(map[string]any{
		"totp_secret":       "",
		"totp_enabled":      0,
		"totp_confirmed_at": 0,
		"recovery_codes":    "",
	}).Error; err != nil {
		return nil, err
	}
	_ = u.UsersRepo.ClearTableCache(ctx, user.Id)
	return &web.UserTotpCloseResponse{}, nil
}

// TotpVerify 用登录返回的受限 token 校验谷歌验证码，通过后返回正常登录参数。
func (u *User) TotpVerify(ctx context.Context, in *web.UserTotpVerifyRequest) (*web.UserTotpVerifyResponse, error) {
	cfg, err := u.totpConfig(false)
	if err != nil {
		return nil, err
	}
	session, err := middleware.FormContext[entity.WebClaims](ctx)
	if err != nil || session.UserId == 0 || !session.TotpPending() {
		return nil, errorx.New(403, "请使用登录返回的验证票据")
	}
	user, err := u.UsersRepo.FindById(ctx, int(session.UserId))
	if err != nil || user == nil || user.Id == 0 {
		return nil, errorx.New(404, "用户不存在")
	}
	if user.TotpEnabled != 1 || user.TotpSecret == "" {
		return nil, errorx.New(400, "尚未开启谷歌验证器")
	}
	code := strings.TrimSpace(in.GetCode())
	secret, err := totp.Decrypt(cfg, user.TotpSecret)
	if err != nil {
		return nil, err
	}
	if totp.Validate(cfg, code, secret) {
		if err = markTotpCodeUsed(ctx, u.Redis, user.Id, code); err != nil {
			return nil, err
		}
	} else {
		nextCodes, matched, consumeErr := totp.ConsumeRecovery(cfg, user.RecoveryCodes, code)
		if consumeErr != nil {
			return nil, consumeErr
		}
		if !matched {
			return nil, errorx.New(400, "谷歌验证码错误")
		}
		if err = u.UsersRepo.Db.WithContext(ctx).Model(&model.Users{}).Where("id = ?", user.Id).Update("recovery_codes", nextCodes).Error; err != nil {
			return nil, err
		}
		_ = u.UsersRepo.ClearTableCache(ctx, user.Id)
	}

	token, expires, err := issueWebToken(u.Config, entity.WebClaims{UserId: session.UserId}, time.Duration(u.Config.Jwt.ExpiresTime)*time.Second)
	if err != nil {
		return nil, err
	}
	u.blacklistCurrentToken(ctx)
	recordUserLogin(ctx, u.UsersRepo, int(session.UserId), session.Platform)
	publishLogin(ctx, u.Redis, int(session.UserId), session.Platform)
	return &web.UserTotpVerifyResponse{
		Type:        "Bearer",
		AccessToken: token,
		ExpiresIn:   expires,
		IsTrans:     int32(user.IsTrans),
		TotpEnabled: 1,
	}, nil
}

func (u *User) blacklistCurrentToken(ctx context.Context) {
	if u.Redis == nil {
		return
	}
	token := middleware.GetAuthTokenFromContext(ctx)
	if token == "" || u.Config == nil || u.Config.Jwt == nil {
		return
	}
	claims, err := jwtutil.ParseWithClaims[entity.WebClaims]([]byte(u.Config.Jwt.Secret), token)
	ttl := 5 * time.Minute
	if err == nil && claims.ExpiresAt != nil {
		if left := time.Until(claims.ExpiresAt.Time); left > 0 {
			ttl = left
		}
	}
	_ = cache.NewJwtTokenStorage(u.Redis).SetBlackList(ctx, token, ttl)
}

func totpAccount(user *model.Users) string {
	if name := strings.TrimSpace(user.Username); name != "" {
		return name
	}
	if email := strings.TrimSpace(user.Email); email != "" {
		return email
	}
	return fmt.Sprintf("user-%d", user.Id)
}

func totpSetupKey(uid int) string {
	return fmt.Sprintf("im:totp:setup:%d", uid)
}
