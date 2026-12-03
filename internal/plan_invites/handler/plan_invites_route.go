package handler

import (
	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/http/middleware"
	"github.com/gin-gonic/gin"
)

func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	// Pública: a tela de cadastro abre o link e mostra o plano.
	r.GET("/plan-invites/:token", h.GetPublicPlanInvite)

	// Painel adm (protrack-adm-web): só o token do admin da plataforma.
	admin := r.Group("/platform/plan-invites")
	admin.Use(middleware.PlatformAuthMiddleware(h.jwtManager, h.blacklist))
	admin.Use(middleware.RequireRole("SUPER_ADMIN"))
	{
		admin.POST("", h.CreatePlanInvite)
		admin.GET("", h.ListPlanInvites)
		admin.PATCH("/:id/revoke", h.RevokePlanInvite)
	}
}
