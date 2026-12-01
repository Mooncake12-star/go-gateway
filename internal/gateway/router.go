package gateway

import (
	"net/http"

	"github.com/Mooncake12-star/go-gateway/internal/auth"
	"github.com/Mooncake12-star/go-gateway/internal/config"
	"github.com/Mooncake12-star/go-gateway/internal/middleware"
	"github.com/gin-gonic/gin"
)

// NewRouter 组装中间件链：Recovery → 限流 → (JWT) → 熔断 → Handler。
// 不同下游使用独立熔断器，避免用户服务故障拖垮短链跳转。
func NewRouter(h *Handler, cfg *config.Config, limiter *middleware.RateLimiter) *gin.Engine {
	r := gin.New()
	r.Use(gin.Logger(), middleware.Recovery())

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	limit := limiter.Middleware()

	// 认证接口：只走限流 + 用户服务熔断。
	authAPI := r.Group("/api/v1/auth", limit, middleware.CircuitBreaker("user"))
	authAPI.POST("/register", h.Register)
	authAPI.POST("/login", h.Login)

	// 跳转接口：公开访问，限流 + 链路服务熔断。
	redirect := r.Group("/s", limit, middleware.CircuitBreaker("link"))
	redirect.GET("/:code", h.Resolve)

	// 写接口：限流 + JWT 鉴权 + 链路服务熔断。
	api := r.Group("/api/v1", limit, auth.Middleware(cfg.JWT.Secret), middleware.CircuitBreaker("link"))
	api.POST("/links", h.CreateShortLink)

	return r
}
