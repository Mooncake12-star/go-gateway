package middleware

import (
	"errors"
	"net/http"

	"github.com/Mooncake12-star/go-gateway/internal/config"
	"github.com/Mooncake12-star/go-gateway/internal/response"
	"github.com/gin-gonic/gin"
	"github.com/sony/gobreaker"
)

// CircuitBreaker 用熔断器包住整段 handler 链。
// 下游持续 5xx 时熔断器打开，后续请求直接返回降级响应，不再打到下游。
func CircuitBreaker(name string) gin.HandlerFunc {
	cfg := config.Get().Circuit
	breaker := gobreaker.NewCircuitBreaker(gobreaker.Settings{
		Name:        name,
		MaxRequests: cfg.MaxRequests,
		Interval:    cfg.Interval.D(),
		Timeout:     cfg.Timeout.D(),
		ReadyToTrip: func(counts gobreaker.Counts) bool {
			if counts.Requests < 5 {
				return false
			}
			return float64(counts.TotalFailures)/float64(counts.Requests) >= cfg.FailureRatio
		},
	})

	return func(c *gin.Context) {
		_, err := breaker.Execute(func() (any, error) {
			c.Next()
			if c.Writer.Status() >= http.StatusInternalServerError {
				return nil, errors.New("upstream failure")
			}
			return nil, nil
		})
		// 熔断打开或半开探测被拒绝时，直接降级；此时 c.Next() 未执行，响应头还没写。
		if (errors.Is(err, gobreaker.ErrOpenState) || errors.Is(err, gobreaker.ErrTooManyRequests)) && !c.Writer.Written() {
			response.Fail(c, http.StatusServiceUnavailable, 503, "service degraded, please retry later")
			c.Abort()
		}
	}
}
