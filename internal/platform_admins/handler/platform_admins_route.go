package handler

import "github.com/gin-gonic/gin"

func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	r.POST("/auth/platform/login", h.Login) // sem AuthMiddleware, é login
	r.POST("/auth/platform/refresh", h.Refresh)
	// Sem PlatformAuthMiddleware: com o access token já expirado o logout ainda
	// precisa revogar o refresh token
	r.POST("/auth/platform/logout", h.Logout)
}
