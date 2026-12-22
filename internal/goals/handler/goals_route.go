package handler

import (
	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/http/middleware"
	"github.com/gin-gonic/gin"
)

// Qualquer usuário autenticado vê as próprias metas e as da empresa; só o
// ADMIN da empresa cadastra, altera, exclui e acompanha todos os usuários.
func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	goals := r.Group("/goals")
	goals.Use(middleware.AuthMiddleware(h.jwtManager, h.blacklist))
	goals.GET("/me", h.Mine)

	admin := goals.Group("")
	admin.Use(middleware.RequireRole("ADMIN"))
	{
		admin.GET("", h.List)
		admin.POST("", h.Create)
		admin.GET("/users", h.UsersProgress)
		admin.GET("/:id", h.Get)
		admin.PUT("/:id", h.Update)
		admin.DELETE("/:id", h.Delete)
	}
}
