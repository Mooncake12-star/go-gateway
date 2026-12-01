// Package middleware 提供网关侧的 Gin 中间件：令牌桶限流与熔断降级。
package middleware

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/Mooncake12-star/go-gateway/internal/config"
	"github.com/Mooncake12-star/go-gateway/internal/response"
	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

type visitor struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

// RateLimiter 按客户端 IP 维护独立令牌桶。
type RateLimiter struct {
	mu       sync.Mutex
	visitors map[string]*visitor
}

func NewRateLimiter() *RateLimiter {
	return &RateLimiter{visitors: make(map[string]*visitor)}
}

func (rl *RateLimiter) get(ip string) *rate.Limiter {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	cfg := config.Get().RateLimit
	if v, ok := rl.visitors[ip]; ok {
		v.lastSeen = time.Now()
		return v.limiter
	}
	l := rate.NewLimiter(rate.Limit(cfg.RefillPerSec), cfg.Capacity)
	rl.visitors[ip] = &visitor{limiter: l, lastSeen: time.Now()}
	return l
}

// StartCleanup 定期清理长期不活跃的 IP，避免 map 无界增长。
func (rl *RateLimiter) StartCleanup(ctx context.Context, interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				rl.mu.Lock()
				for k, v := range rl.visitors {
					if time.Since(v.lastSeen) > 10*time.Minute {
						delete(rl.visitors, k)
					}
				}
				rl.mu.Unlock()
			}
		}
	}()
}

// Middleware 每次请求同步一次配置，使 etcd 热更新即时生效。
func (rl *RateLimiter) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		cfg := config.Get().RateLimit
		l := rl.get(c.ClientIP())
		l.SetLimit(rate.Limit(cfg.RefillPerSec))
		l.SetBurst(cfg.Capacity)
		if !l.Allow() {
			response.Fail(c, http.StatusTooManyRequests, 429, "rate limit exceeded")
			c.Abort()
			return
		}
		c.Next()
	}
}
