package entity

const (
	JwtIssuerWeb   = "web"
	JwtIssuerAdmin = "admin"

	// WebScopeTotp 登录后尚未完成谷歌验证，只能访问验证码接口。
	WebScopeTotp = "totp"
	// WebTotpVerifyPath 登录第二步校验谷歌验证码的接口。
	WebTotpVerifyPath = "/api/v1/user/totp/verify"
)

type WebClaims struct {
	UserId   int32  `json:"user_id"`
	Scope    string `json:"scope,omitempty"`
	Platform string `json:"platform,omitempty"`
}

// TotpPending 为 true 时，这张票据还不能访问业务接口。
func (w WebClaims) TotpPending() bool {
	return w.Scope == WebScopeTotp
}

func (w WebClaims) GetAuthID() int {
	return int(w.UserId)
}

type AdminClaims struct {
	AdminId int32 `json:"admin_id"`
}

func (a AdminClaims) GetAuthID() int {
	return int(a.AdminId)
}
