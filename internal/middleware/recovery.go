package middleware

import (
	"log"
	"net/http"

	"github.com/Mooncake12-star/go-gateway/internal/response"
	"github.com/gin-gonic/gin"
)

// Recovery 把 panic 转成统一 500 响应，避免框架默认输出破坏响应结构。
func Recovery() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if err := recover(); err != nil {
				log.Printf("[panic] %s %s: %v", c.Request.Method, c.Request.URL.Path, err)
				if !c.Writer.Written() {
					response.Fail(c, http.StatusInternalServerError, 500, "internal server error")
				}
				c.Abort()
			}
		}()
		c.Next()
	}
}
