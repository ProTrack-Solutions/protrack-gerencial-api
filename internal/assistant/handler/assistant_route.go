package handler

import (
	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/http/middleware"
	"github.com/gin-gonic/gin"
)

func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	assistant := r.Group("/assistant").Use(middleware.AuthMiddleware(h.jwtManager, h.blacklist))
	// O assistente só lê relatórios: quem não tem o módulo de relatórios não usa
	assistant.Use(middleware.RequireModule("reports", h.queries))
	{
		assistant.POST("/chat", h.Chat)
		assistant.POST("/chat/stream", h.ChatStream)
		assistant.POST("/interactions/:id/feedback", h.Feedback)
	}
}
