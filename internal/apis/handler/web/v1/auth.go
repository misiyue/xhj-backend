package v1

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/mojocn/base64Captcha"

	"github.com/gzydong/go-chat/internal/pkg/core/errorx"
	"github.com/gzydong/go-chat/internal/pkg/core/middleware"
	"github.com/gzydong/go-chat/internal/pkg/encrypt/aesutil"
	"github.com/gzydong/go-chat/internal/pkg/encrypt/rsautil"
	"github.com/gzydong/go-chat/internal/pkg/jwtutil"
	"github.com/gzydong/go-chat/internal/pkg/utils"
	"github.com/gzydong/go-chat/internal/repository/model"
	"github.com/redis/go-redis/v9"

	"github.com/gzydong/go-chat/api/pb/web/v1"
	"github.com/gzydong/go-chat/config"
	"github.com/gzydong/go-chat/internal/entity"
	"github.com/gzydong/go-chat/internal/pkg/jsonutil"
	"github.com/gzydong/go-chat/internal/pkg/logger"
	"github.com/gzydong/go-chat/internal/repository/cache"
	"github.com/gzydong/go-chat/internal/repository/repo"
	"github.com/gzydong/go-chat/internal/service"
)

var _ web.IAuthHandler = (*Auth)(nil)

type Auth struct {
	Config              *config.Config
	Redis               *redis.Client
	RegisterLimiter     *cache.RegisterLimiter
	JwtTokenStorage     *cache.JwtTokenStorage
	RedisLock           *cache.RedisLock
	RobotRepo           *repo.Robot
	OAuthUsersRepo      *repo.OAuthUsers
	UsersRepo           *repo.Users
	AppDictRepo         *repo.AppDict
	InviteCodeService   service.IInviteCodeService
	SmsService          service.ISmsService
	EmailService        service.IEmailService
	UserService         service.IUserService
	ArticleClassService service.IArticleClassService
	Rsa                 rsautil.IRsa
	OauthService        service.IOAuthService
	AesUtil             aesutil.IAesUtil
	ICaptcha            *base64Captcha.Captcha
}

// Login 登录
//
//	@Summary		登录
//	@Description	使用账号（请求字段 mobile，按 users.username 或 users.email 精确匹配）与密码进行身份验证
//	@Tags			认证
//	@Accept			json
//	@Produce		json
//	@Param			request	body		web.AuthLoginRequest	true	"登录请求"
//	@Success		200		{object}	web.AuthLoginResponse
//	@Router			/api/v1/auth/login [post]
func (a *Auth) Login(ctx context.Context, in *web.AuthLoginRequest) (*web.AuthLoginResponse, error) {
	skipCaptcha := a.Config.App != nil && a.Config.App.DisableLoginCaptcha
	if !skipCaptcha && in.CaptchaVoucher != "" {
		if in.GetCaptchaVoucher() == "" || in.GetCaptcha() == "" {
			return nil, errorx.New(400, "请输入图形验证码")
		}
		if a.ICaptcha == nil || !a.ICaptcha.Verify(in.GetCaptchaVoucher(), in.GetCaptcha(), true) {
			return nil, errorx.New(400, "图形验证码错误或已过期")
		}
	}

	password, err := a.Rsa.Decrypt(in.Password)
	if err != nil {
		return nil, err
	}

	account := strings.TrimSpace(in.GetMobile())
	if account == "" {
		return nil, errorx.New(400, "请填写登录账号")
	}

	user, err := a.UserService.Login(ctx, account, string(password))
	if err != nil {
		return nil, err
	}

	authorize, limited, err := a.sessionFor(user, in.Platform)
	if err != nil {
		return nil, err
	}
	if !limited {
		recordUserLogin(ctx, a.UsersRepo, user.Id, in.Platform)
		publishLogin(ctx, a.Redis, user.Id, in.Platform)
	}

	return &web.AuthLoginResponse{
		Type:        authorize.Type,
		AccessToken: authorize.AccessToken,
		ExpiresIn:   authorize.ExpiresIn,
		IsTrans:     int32(user.IsTrans),
		TotpEnabled: authorize.TotpEnabled,
	}, nil
}

// Captcha 获取登录用图形验证码（先调本接口再登录）；响应中的 disable_login_captcha 与配置 app.disable_login_captcha 一致
func (a *Auth) Captcha(ctx context.Context, _ *web.AuthCaptchaRequest) (*web.AuthCaptchaResponse, error) {
	disabled := a.Config.App != nil && a.Config.App.DisableLoginCaptcha
	if disabled {
		return &web.AuthCaptchaResponse{
			DisableLoginCaptcha: true,
			Voucher:             "",
			Captcha:             "",
		}, nil
	}
	if a.ICaptcha == nil {
		return nil, errorx.New(500, "验证码服务未就绪")
	}
	voucher, imageB64, _, err := a.ICaptcha.Generate()
	if err != nil {
		return nil, err
	}
	return &web.AuthCaptchaResponse{
		DisableLoginCaptcha: false,
		Voucher:             voucher,
		Captcha:             imageB64,
	}, nil
}

// Register 注册
//
//	@Summary		注册
//	@Description	创建新用户账户
//	@Tags			认证
//	@Accept			json
//	@Produce		json
//	@Param			request	body		web.AuthRegisterRequest	true	"注册请求"
//	@Success		200		{object}	web.AuthRegisterResponse
//	@Router			/api/v1/auth/register [post]
func (a *Auth) Register(ctx context.Context, in *web.AuthRegisterRequest) (*web.AuthRegisterResponse, error) {
	// 至少需要手机号或邮箱其中一个
	if in.Mobile == "" && in.Email == "" {
		return nil, errorx.New(400, "手机号或邮箱至少需要提供一个")
	}

	// 检查是否允许手机号注册
	if in.Mobile != "" && !a.Config.App.AllowPhoneRegistration {
		return nil, entity.ErrPhoneRegistrationDisabled
	}

	if in.Mobile != "" && !utils.IsMobile(in.Mobile) {
		return nil, errorx.New(400, "手机号格式不对")
	}

	if err := a.ensureRegisterEmailAllowed(ctx, in.Email); err != nil {
		return nil, err
	}

	// 邀请码：填写后必须能解析到邀请人，写入 users.invite_user_id（不再静默忽略）
	var inviteUserId int
	var tableInviteCode string
	inviteCode := strings.TrimSpace(in.GetInviteCode())
	if a.Config.App.RequireInviteCode && inviteCode == "" {
		return nil, errorx.New(400, "邀请码不能为空")
	}
	if inviteCode != "" {
		uid, usedTableCode, err := a.resolveRegisterInviter(ctx, inviteCode)
		if err != nil {
			return nil, err
		}
		if uid <= 0 {
			return nil, errorx.New(400, "邀请码无效")
		}
		inviteUserId = uid
		if usedTableCode {
			tableInviteCode = inviteCode
		}
	}

	// 如果提供了手机号，验证短信验证码
	if in.Mobile != "" {
		if in.SmsCode == "" {
			return nil, errorx.New(400, "短信验证码不能为空")
		}
		// 验证短信验证码是否正确
		if !a.SmsService.Verify(ctx, entity.SmsRegisterChannel, in.Mobile, in.SmsCode) {
			return nil, entity.ErrSmsCodeError
		}
	}

	// 如果提供了邮箱，验证邮箱验证码
	if in.Email != "" {
		if in.EmailCode == "" {
			return nil, errorx.New(400, "邮箱验证码不能为空")
		}
		logger.InfofContext(ctx, "[Register] Verifying email code - email: %s, channel: %s, code: %s", in.Email, entity.EmailRegisterChannel, in.EmailCode)
		// 验证邮箱验证码是否正确
		if !a.EmailService.Verify(ctx, entity.EmailRegisterChannel, in.Email, in.EmailCode) {
			logger.ErrorfContext(ctx, "[Register] Email verification failed - email: %s, channel: %s, code: %s", in.Email, entity.EmailRegisterChannel, in.EmailCode)
			return nil, errorx.New(400, "邮箱验证码错误或已过期")
		}
		logger.InfofContext(ctx, "[Register] Email verification succeeded - email: %s", in.Email)
	}

	password, err := a.Rsa.Decrypt(in.Password)
	if err != nil {
		return nil, err
	}
	if !utils.ValidRegisterPassword(string(password)) {
		return nil, errorx.New(400, utils.RegisterPasswordRule)
	}

	appCfg := a.Config.App
	ipLimit, devLimit := 0, 0
	if appCfg != nil {
		ipLimit = appCfg.RegisterIPLimit
		devLimit = appCfg.RegisterDeviceLimit
	}
	deviceCode := strings.TrimSpace(in.GetDeviceCode())
	if devLimit > 0 && deviceCode == "" {
		return nil, errorx.New(400, "请提供设备码")
	}

	clientIP := middleware.ClientIPFromContext(ctx)

	var releaseIP, releaseDev func(context.Context)

	if a.RegisterLimiter != nil && ipLimit > 0 {
		var relErr error
		releaseIP, relErr = a.RegisterLimiter.TryAcquireIP(ctx, clientIP, ipLimit)
		if relErr != nil {
			if errors.Is(relErr, cache.ErrRegisterIPExceeded) {
				return nil, errorx.New(429, "账号注册次数已达上限")
			}
			return nil, relErr
		}
	}

	if a.RegisterLimiter != nil && devLimit > 0 {
		var relErr error
		releaseDev, relErr = a.RegisterLimiter.TryAcquireDevice(ctx, deviceCode, devLimit)
		if relErr != nil {
			if releaseIP != nil {
				releaseIP(ctx)
			}
			if errors.Is(relErr, cache.ErrRegisterDeviceExceeded) {
				return nil, errorx.New(429, "账号注册次数已达上限")
			}
			return nil, relErr
		}
	}

	user, err := a.UserService.Register(ctx, &service.UserRegisterOpt{
		Nickname:     in.Nickname,
		Mobile:       in.Mobile,
		Email:        in.Email,
		Password:     string(password),
		Platform:     in.Platform,
		InviteUserId: inviteUserId,
		DeviceCode:   deviceCode,
		// Username 由服务端按自增 user_id 自动生成（xhj + 字母/数字/-_+=），忽略客户端传入
	})

	if err != nil {
		if releaseIP != nil {
			releaseIP(ctx)
		}
		if releaseDev != nil {
			releaseDev(ctx)
		}
		return nil, err
	}

	// 删除短信验证码（如果使用了）
	if in.Mobile != "" && in.SmsCode != "" {
		a.SmsService.Delete(ctx, entity.SmsRegisterChannel, in.Mobile)
	}

	// 删除邮箱验证码（如果使用了）
	if in.Email != "" && in.EmailCode != "" {
		a.EmailService.Delete(ctx, entity.EmailRegisterChannel, in.Email)
	}

	if tableInviteCode != "" && a.InviteCodeService != nil {
		if useErr := a.InviteCodeService.UseInviteCode(ctx, tableInviteCode, user.Id); useErr != nil {
			logger.Errorf("register use invite_code table failed: user_id=%d code=%s err=%s", user.Id, tableInviteCode, useErr.Error())
		}
	}

	authorize, err := a.authorize(user.Id)
	if err != nil {
		return nil, err
	}
	recordUserLogin(ctx, a.UsersRepo, user.Id, in.Platform)

	return &web.AuthRegisterResponse{
		Type:        authorize.Type,
		AccessToken: authorize.AccessToken,
		ExpiresIn:   authorize.ExpiresIn,
	}, nil
}

const regEmailWhiteListKey = "reg_email_white_list"

// ensureRegisterEmailAllowed 在 app_dict.reg_email_white_list 启用且 value 非空时，
// 要求注册邮箱命中逗号分隔的白名单；未配置、值为空或 status=0 时不限制。
func (a *Auth) ensureRegisterEmailAllowed(ctx context.Context, email string) error {
	if a.AppDictRepo == nil {
		return nil
	}
	row, err := a.AppDictRepo.FindByKey(ctx, regEmailWhiteListKey)
	if err != nil {
		return err
	}
	if row == nil || row.Status != 1 || strings.TrimSpace(row.Value) == "" {
		return nil
	}
	if !emailMatchesWhiteList(email, row.Value) {
		return errorx.New(400, "请使用有效邮箱进行注册")
	}
	return nil
}

// emailMatchesWhiteList 判断邮箱是否命中白名单。raw 为空或仅空白分隔时不限制。
// 条目以 @ 开头时按后缀匹配（如 @163.com），含 @ 时按完整邮箱匹配，否则按 @域名 后缀匹配。
func emailMatchesWhiteList(email, raw string) bool {
	items := splitEmailWhiteList(raw)
	if len(items) == 0 {
		return true
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return false
	}
	for _, item := range items {
		switch {
		case strings.HasPrefix(item, "@"):
			if strings.HasSuffix(email, item) {
				return true
			}
		case strings.Contains(item, "@"):
			if email == item {
				return true
			}
		default:
			if strings.HasSuffix(email, "@"+item) {
				return true
			}
		}
	}
	return false
}

func splitEmailWhiteList(raw string) []string {
	raw = strings.ReplaceAll(raw, "，", ",")
	parts := strings.Split(raw, ",")
	items := make([]string, 0, len(parts))
	for _, part := range parts {
		item := strings.ToLower(strings.TrimSpace(part))
		if item == "" {
			continue
		}
		items = append(items, item)
	}
	return items
}

// resolveRegisterInviter 解析注册邀请码对应的邀请人 users.id。
// 先查 users.invite_code（当前邀请码），再回落 invite_code 表（历史 INV 码）。
func (a *Auth) resolveRegisterInviter(ctx context.Context, code string) (inviterID int, usedTable bool, err error) {
	if a.UsersRepo != nil {
		inviter, findErr := a.UsersRepo.FindByInviteCode(ctx, code)
		if findErr != nil {
			return 0, false, findErr
		}
		if inviter != nil && inviter.Id > 0 && !inviter.IsUnavailable() {
			return inviter.Id, false, nil
		}
	}
	if a.InviteCodeService != nil {
		ok, uid, resolveErr := a.InviteCodeService.ResolveInviter(ctx, code)
		if resolveErr != nil {
			return 0, false, resolveErr
		}
		if ok && uid > 0 {
			return uid, true, nil
		}
	}
	return 0, false, nil
}

// Forget 找回密码
//
//	@Summary		找回密码
//	@Description	使用邮箱验证码重置用户密码
//	@Tags			认证
//	@Accept			json
//	@Produce		json
//	@Param			request	body		web.AuthForgetRequest	true	"找回密码请求"
//	@Success		200		{object}	web.AuthForgetResponse
//	@Router			/api/v1/auth/forget [post]
func (a *Auth) Forget(ctx context.Context, in *web.AuthForgetRequest) (*web.AuthForgetResponse, error) {
	if !utils.IsEmail(in.Email) {
		return nil, errorx.New(400, "邮箱格式不正确")
	}

	// 验证邮箱验证码是否正确
	if !a.EmailService.Verify(ctx, entity.EmailForgetAccountChannel, in.Email, in.EmailCode) {
		return nil, errorx.New(400, "邮箱验证码错误")
	}

	password, err := a.Rsa.Decrypt(in.Password)
	if err != nil {
		return nil, err
	}

	if _, err := a.UserService.Forget(ctx, &service.UserForgetOpt{
		Email:     in.Email,
		Password:  string(password),
		EmailCode: in.EmailCode,
	}); err != nil {
		return nil, err
	}

	a.EmailService.Delete(ctx, entity.EmailForgetAccountChannel, in.Email)

	return &web.AuthForgetResponse{}, nil
}

// Oauth 获取 oauth2.0 跳转地址
//
//	@Summary		OAuth 授权链接
//	@Description	获取 OAuth2.0 授权跳转地址
//	@Tags			认证
//	@Accept			json
//	@Produce		json
//	@Param			request	body		web.AuthOauthRequest	true	"OAuth 请求"
//	@Success		200		{object}	web.AuthOauthResponse
//	@Router			/api/v1/auth/oauth [post]
func (a *Auth) Oauth(ctx context.Context, in *web.AuthOauthRequest) (*web.AuthOauthResponse, error) {
	uri, err := a.OauthService.GetAuthURL(ctx, model.OAuthType(in.OauthType))
	if err != nil {
		return nil, err
	}

	return &web.AuthOauthResponse{Uri: uri}, nil
}

// OauthBind 绑定第三方登录接口
//
//	@Summary		OAuth 绑定
//	@Description	将第三方账户绑定到用户账户
//	@Tags			认证
//	@Accept			json
//	@Produce		json
//	@Param			request	body		web.AuthOAuthBindRequest	true	"OAuth 绑定请求"
//	@Success		200		{object}	web.AuthOAuthBindResponse
//	@Router			/api/v1/auth/oauth/bind [post]
func (a *Auth) OauthBind(ctx context.Context, in *web.AuthOAuthBindRequest) (*web.AuthOAuthBindResponse, error) {
	decrypt, err := a.AesUtil.Decrypt(in.BindToken)
	if err != nil {
		return nil, err
	}

	var data = BindTokenInfo{}
	if err := jsonutil.Unmarshal(decrypt, &data); err != nil {
		return nil, err
	}

	info, err := a.OAuthUsersRepo.FindById(ctx, data.Id)
	if err != nil {
		return nil, err
	}

	if info.UserId != 0 {
		user, err := a.UsersRepo.FindById(ctx, int(info.UserId))
		if err != nil || user == nil || user.Id == 0 {
			return nil, entity.ErrUserNotExist
		}
		authorize, limited, err := a.sessionFor(user, "")
		if err != nil {
			return nil, err
		}
		if !limited {
			recordUserLogin(ctx, a.UsersRepo, user.Id, "")
		}

		return &web.AuthOAuthBindResponse{
			Authorize: authorize,
		}, nil
	}

	if !a.SmsService.Verify(ctx, entity.SmsOauthBindChannel, in.Mobile, in.SmsCode) {
		return nil, entity.ErrSmsCodeError
	}

	userId, err := a.UserService.OauthBind(ctx, in.Mobile, info)
	if err != nil {
		return nil, err
	}

	a.SmsService.Delete(ctx, entity.SmsOauthBindChannel, in.Mobile)

	authorize, err := a.authorize(userId)
	if err != nil {
		return nil, err
	}
	recordUserLogin(ctx, a.UsersRepo, userId, "")

	return &web.AuthOAuthBindResponse{
		Authorize: authorize,
	}, nil
}

// OauthLogin 第三方登录接口
//
//	@Summary		OAuth 登录
//	@Description	使用第三方账户登录
//	@Tags			认证
//	@Accept			json
//	@Produce		json
//	@Param			request	body		web.AuthOauthLoginRequest	true	"OAuth 登录请求"
//	@Success		200		{object}	web.AuthOauthLoginResponse
//	@Router			/api/v1/auth/oauth/login [post]
func (a *Auth) OauthLogin(ctx context.Context, in *web.AuthOauthLoginRequest) (*web.AuthOauthLoginResponse, error) {

	oAuthInfo, err := a.OauthService.HandleCallback(ctx, model.OAuthType(in.OauthType), in.Code, in.State)
	if err != nil {
		return nil, err
	}

	// 有会员信息直接返回登录信息
	if oAuthInfo.UserId > 0 {
		user, err := a.UsersRepo.FindById(ctx, int(oAuthInfo.UserId))
		if err != nil || user == nil || user.Id == 0 {
			return nil, entity.ErrUserNotExist
		}
		if user.IsCancelled() {
			return nil, entity.ErrAccountOrPassword
		}
		if user.IsDisabled() {
			return nil, entity.ErrAccountDisabled
		}

		authorize, limited, err := a.sessionFor(user, "")
		if err != nil {
			return nil, err
		}
		if !limited {
			recordUserLogin(ctx, a.UsersRepo, user.Id, "")
		}

		return &web.AuthOauthLoginResponse{
			IsAuthorize: "Y",
			Authorize:   authorize,
		}, nil
	}

	ciphertext, err := a.AesUtil.Encrypt(jsonutil.Encode(BindTokenInfo{
		Id:        oAuthInfo.Id,
		Type:      string(oAuthInfo.OAuthType),
		Timestamp: time.Now().Unix(),
	}))

	if err != nil {
		return nil, err
	}

	return &web.AuthOauthLoginResponse{
		IsAuthorize: "N",
		BindToken:   ciphertext,
	}, nil
}

// 生成 JWT Token
func (a *Auth) authorize(uid int) (*web.Authorize, error) {
	token, expires, err := issueWebToken(a.Config, entity.WebClaims{UserId: int32(uid)}, time.Duration(a.Config.Jwt.ExpiresTime)*time.Second)
	if err != nil {
		return nil, err
	}

	return &web.Authorize{
		AccessToken: token,
		ExpiresIn:   expires,
		Type:        "Bearer",
	}, nil
}

type BindTokenInfo struct {
	Id        int32  `json:"id"`
	Type      string `json:"type"`
	Timestamp int64  `json:"timestamp"`
}

// EmailLogin 邮箱验证码登录
//
//	@Summary		邮箱登录
//	@Description	使用邮箱和验证码进行身份验证
//	@Tags			认证
//	@Accept			json
//	@Produce		json
//	@Param			request	body		web.AuthEmailLoginRequest	true	"邮箱登录请求"
//	@Success		200		{object}	web.AuthEmailLoginResponse
//	@Router			/api/v1/auth/email-login [post]
func (a *Auth) EmailLogin(ctx context.Context, in *web.AuthEmailLoginRequest) (*web.AuthEmailLoginResponse, error) {
	if in.Email == "" {
		return nil, errorx.New(400, "邮箱不能为空")
	}

	// 验证邮箱验证码是否正确
	if !a.EmailService.Verify(ctx, entity.EmailLoginChannel, in.Email, in.EmailCode) {
		return nil, errorx.New(400, "邮箱验证码错误或已过期")
	}

	// 根据邮箱查找用户
	user, err := a.UsersRepo.FindByEmail(ctx, in.Email)
	if err != nil {
		return nil, errorx.New(400, "该邮箱尚未注册")
	}

	if user.IsCancelled() {
		return nil, entity.ErrAccountOrPassword
	}
	if user.IsDisabled() {
		return nil, entity.ErrAccountDisabled
	}

	// 删除验证码
	a.EmailService.Delete(ctx, entity.EmailLoginChannel, in.Email)

	authorize, limited, err := a.sessionFor(user, in.Platform)
	if err != nil {
		return nil, err
	}
	if !limited {
		recordUserLogin(ctx, a.UsersRepo, user.Id, in.Platform)
		publishLogin(ctx, a.Redis, user.Id, in.Platform)
	}

	return &web.AuthEmailLoginResponse{
		Type:        authorize.Type,
		AccessToken: authorize.AccessToken,
		ExpiresIn:   authorize.ExpiresIn,
		TotpEnabled: authorize.TotpEnabled,
	}, nil
}

// RefreshToken 刷新 Token
//
//	@Summary		刷新 Token
//	@Description	刷新用户访问令牌
//	@Tags			认证
//	@Accept			json
//	@Produce		json
//	@Success		200		{object}	web.AuthRefreshTokenResponse
//	@Router			/api/v1/auth/refresh-token [post]
//	@Security		Bearer
func (a *Auth) RefreshToken(ctx context.Context, in *web.AuthRefreshTokenRequest) (*web.AuthRefreshTokenResponse, error) {
	claims, err := middleware.FormContext[entity.WebClaims](ctx)
	if err != nil || claims.UserId == 0 {
		return nil, errorx.New(401, "未授权")
	}
	if claims.TotpPending() {
		return nil, errorx.New(403, "请先完成谷歌验证")
	}
	uid := int(claims.UserId)

	// 刷新为 72 小时
	expiresIn := int32(72 * 3600)
	token, err := jwtutil.NewTokenWithClaims(
		[]byte(a.Config.Jwt.Secret), entity.WebClaims{
			UserId: int32(uid),
		},
		func(c *jwt.RegisteredClaims) {
			c.Issuer = entity.JwtIssuerWeb
		},
		jwtutil.WithTokenExpiresAt(time.Duration(expiresIn)*time.Second),
	)

	if err != nil {
		return nil, err
	}

	return &web.AuthRefreshTokenResponse{
		AccessToken: token,
		ExpiresIn:   expiresIn,
		Type:        "Bearer",
	}, nil
}

// Logout 退出登录：将当前 token 加入黑名单使其失效
//
//	@Summary		退出登录
//	@Description	用户退出登录，使当前 token 失效
//	@Tags			认证
//	@Accept			json
//	@Produce		json
//	@Success		200	{object}	web.AuthLogoutResponse
//	@Router			/api/v1/auth/logout [post]
//	@Security		Bearer
func (a *Auth) Logout(ctx context.Context, _ *web.AuthLogoutRequest) (*web.AuthLogoutResponse, error) {
	token := middleware.GetAuthTokenFromContext(ctx)
	if token == "" {
		return &web.AuthLogoutResponse{Success: true, Message: "ok"}, nil
	}
	if a.JwtTokenStorage != nil {
		claims, err := jwtutil.ParseWithClaims[entity.WebClaims]([]byte(a.Config.Jwt.Secret), token)
		if err == nil && claims.ExpiresAt != nil {
			exp := time.Until(claims.ExpiresAt.Time)
			if exp > 0 {
				if e := a.JwtTokenStorage.SetBlackList(ctx, token, exp); e != nil {
					return &web.AuthLogoutResponse{Success: false, Message: e.Error()}, nil
				}
			} else {
				if e := a.JwtTokenStorage.SetBlackList(ctx, token, 24*time.Hour); e != nil {
					return &web.AuthLogoutResponse{Success: false, Message: e.Error()}, nil
				}
			}
		} else {
			if e := a.JwtTokenStorage.SetBlackList(ctx, token, 24*time.Hour); e != nil {
				return &web.AuthLogoutResponse{Success: false, Message: e.Error()}, nil
			}
		}
	}
	return &web.AuthLogoutResponse{Success: true, Message: "ok"}, nil
}

// Cancel 注销账号：校验邮箱验证码后给 username/email 追加日期后缀，status=3，并使当前 token 失效
//
//	@Summary		注销账号
//	@Description	确认注销后无法再用原账号登录；username、email 追加 _YYYYMMDD 后缀，状态改为已注销
//	@Tags			认证
//	@Accept			json
//	@Produce		json
//	@Param			request	body		web.AuthCancelRequest	true	"注销请求"
//	@Success		200		{object}	web.AuthCancelResponse
//	@Router			/api/v1/auth/cancel [post]
//	@Security		Bearer
func (a *Auth) Cancel(ctx context.Context, in *web.AuthCancelRequest) (*web.AuthCancelResponse, error) {
	uid := middleware.FormContextAuthId[entity.WebClaims](ctx)
	if uid == 0 {
		return nil, errorx.New(401, "未授权")
	}

	user, err := a.UsersRepo.FindById(ctx, uid)
	if err != nil || user == nil || user.Id == 0 {
		return nil, entity.ErrUserNotExist
	}
	if user.IsCancelled() {
		return nil, entity.ErrAccountCancelled
	}
	if user.IsDisabled() {
		return nil, entity.ErrAccountDisabled
	}

	// 注册未满 7 天不允许注销
	if time.Since(user.CreatedAt) < 7*24*time.Hour {
		return nil, errorx.New(400, "为防范恶意批量注册、保障账号安全，账号注册未满7天暂不支持注销操作。请于注册满7天后再次尝试。")
	}

	email := strings.TrimSpace(user.Email)
	if email == "" {
		return nil, errorx.New(400, "当前账号未绑定邮箱，无法注销")
	}

	if !a.EmailService.Verify(ctx, entity.EmailVerifyChannel, email, in.GetEmailCode()) {
		return nil, errorx.New(400, "邮箱验证码错误或已过期")
	}

	suffix := "_" + time.Now().Format("20060102")
	updates := map[string]any{
		"username":   user.Username + suffix,
		"email":      email + suffix,
		"status":     model.UsersStatusCancelled,
		"updated_at": time.Now(),
	}
	if _, err := a.UsersRepo.UpdateById(ctx, user.Id, updates); err != nil {
		return nil, err
	}
	_ = a.UsersRepo.ClearTableCache(ctx, user.Id)
	a.EmailService.Delete(ctx, entity.EmailVerifyChannel, email)

	// 使当前 token 失效（与 Logout 一致）
	token := middleware.GetAuthTokenFromContext(ctx)
	if token != "" && a.JwtTokenStorage != nil {
		claims, err := jwtutil.ParseWithClaims[entity.WebClaims]([]byte(a.Config.Jwt.Secret), token)
		if err == nil && claims.ExpiresAt != nil {
			exp := time.Until(claims.ExpiresAt.Time)
			if exp > 0 {
				_ = a.JwtTokenStorage.SetBlackList(ctx, token, exp)
			} else {
				_ = a.JwtTokenStorage.SetBlackList(ctx, token, 24*time.Hour)
			}
		} else {
			_ = a.JwtTokenStorage.SetBlackList(ctx, token, 24*time.Hour)
		}
	}

	return &web.AuthCancelResponse{}, nil
}
