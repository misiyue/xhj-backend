package middleware

import (
	"context"

	"github.com/gin-gonic/gin"
)

type clientIPCtxKey struct{}
type userAgentCtxKey struct{}

// InjectClientIP 将 gin ClientIP 和 User-Agent 写入 request context，供仅持有 context.Context 的 handler 使用。
func InjectClientIP() gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := context.WithValue(c.Request.Context(), clientIPCtxKey{}, c.ClientIP())
		ctx = context.WithValue(ctx, userAgentCtxKey{}, c.Request.UserAgent())
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}

// ClientIPFromContext 读取客户端 IP；未注入时返回空字符串。
func ClientIPFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(clientIPCtxKey{}).(string)
	return v
}

// UserAgentFromContext 读取客户端 User-Agent；未注入时返回空字符串。
func UserAgentFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(userAgentCtxKey{}).(string)
	return v
}
