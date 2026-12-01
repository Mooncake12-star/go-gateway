// Package response 定义全链路统一响应体，以及 gRPC 错误到 HTTP 的映射规则。
package response

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Response 统一响应结构：code=0 表示成功，非 0 与 HTTP 状态码保持一致。
type Response struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func Success(c *gin.Context, data any) {
	c.JSON(http.StatusOK, Response{Code: 0, Message: "ok", Data: data})
}

func Fail(c *gin.Context, httpCode, code int, msg string) {
	c.JSON(httpCode, Response{Code: code, Message: msg})
}

// FromError 把 gRPC status 映射成对应的 HTTP 状态码，保持网关对外语义一致。
func FromError(c *gin.Context, err error) {
	st, ok := status.FromError(err)
	if !ok {
		Fail(c, http.StatusInternalServerError, 500, "internal error")
		return
	}
	switch st.Code() {
	case codes.InvalidArgument:
		Fail(c, http.StatusBadRequest, 400, st.Message())
	case codes.Unauthenticated:
		Fail(c, http.StatusUnauthorized, 401, st.Message())
	case codes.PermissionDenied:
		Fail(c, http.StatusForbidden, 403, st.Message())
	case codes.NotFound:
		Fail(c, http.StatusNotFound, 404, st.Message())
	case codes.AlreadyExists:
		Fail(c, http.StatusConflict, 409, st.Message())
	case codes.ResourceExhausted:
		Fail(c, http.StatusTooManyRequests, 429, st.Message())
	case codes.Unavailable, codes.DeadlineExceeded:
		Fail(c, http.StatusServiceUnavailable, 503, st.Message())
	default:
		Fail(c, http.StatusInternalServerError, 500, st.Message())
	}
}
