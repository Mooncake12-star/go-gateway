// Package gateway 实现 HTTP 入口，把请求转发给下游 gRPC 服务。
package gateway

import (
	"net/http"
	"strings"

	"github.com/Mooncake12-star/go-gateway/internal/discovery"
	"github.com/Mooncake12-star/go-gateway/internal/response"
	pb "github.com/Mooncake12-star/go-gateway/proto"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	clients *discovery.ClientManager
}

func NewHandler(clients *discovery.ClientManager) *Handler {
	return &Handler{clients: clients}
}

type authRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

func (h *Handler) Register(c *gin.Context) {
	var req authRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, http.StatusBadRequest, 400, "invalid request body")
		return
	}
	_, err := h.clients.UserClient().Register(c.Request.Context(), &pb.RegisterRequest{
		Username: req.Username, Password: req.Password,
	})
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, gin.H{"username": req.Username})
}

func (h *Handler) Login(c *gin.Context) {
	var req authRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, http.StatusBadRequest, 400, "invalid request body")
		return
	}
	resp, err := h.clients.UserClient().Login(c.Request.Context(), &pb.LoginRequest{
		Username: req.Username, Password: req.Password,
	})
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, gin.H{
		"token":      resp.GetToken(),
		"user_id":    resp.GetUserId(),
		"username":   resp.GetUsername(),
		"expires_in": resp.GetExpiresIn(),
	})
}

func (h *Handler) CreateShortLink(c *gin.Context) {
	var req struct {
		LongURL string `json:"long_url" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, http.StatusBadRequest, 400, "invalid request body")
		return
	}
	userID, _ := c.Get("user_id") // 由 JWT 中间件注入
	uid, _ := userID.(int64)

	resp, err := h.clients.LinkClient().CreateShortLink(c.Request.Context(), &pb.CreateShortLinkRequest{
		LongUrl: req.LongURL, UserId: uid,
	})
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, gin.H{
		"short_code": resp.GetShortCode(),
		"short_url":  resp.GetShortUrl(),
		"long_url":   resp.GetLongUrl(),
	})
}

// Resolve 302 跳转；X-Cache-Source 暴露命中层级，便于压测观测缓存效果。
func (h *Handler) Resolve(c *gin.Context) {
	code := strings.TrimSpace(c.Param("code"))
	resp, err := h.clients.LinkClient().ResolveShortCode(c.Request.Context(), &pb.ResolveShortCodeRequest{
		ShortCode: code,
	})
	if err != nil {
		response.FromError(c, err)
		return
	}
	if !resp.GetFound() {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "short link not found"})
		return
	}
	c.Header("X-Cache-Source", resp.GetSource())
	c.Redirect(http.StatusFound, resp.GetLongUrl())
}
