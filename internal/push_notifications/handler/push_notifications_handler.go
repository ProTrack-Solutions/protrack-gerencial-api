package handler

import (
	"errors"
	"net/http"

	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/cache"
	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/http/middleware"
	"github.com/ProTrack-Solutions/protrack-api/internal/auth/adapters/jwt"
	"github.com/ProTrack-Solutions/protrack-api/internal/push_notifications/domain"
	"github.com/ProTrack-Solutions/protrack-api/internal/push_notifications/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type Handler struct {
	service    *service.Service
	jwtManager *jwt.JWTManager
	blacklist  *cache.TokenBlacklist
}

func NewHandler(service *service.Service, jwtManager *jwt.JWTManager, blacklist *cache.TokenBlacklist) *Handler {
	return &Handler{service: service, jwtManager: jwtManager, blacklist: blacklist}
}

func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	tokens := r.Group("/push-tokens")
	tokens.Use(middleware.AuthMiddleware(h.jwtManager, h.blacklist))
	tokens.PUT("", h.RegisterToken)
}

// RegisterToken godoc
// @Summary      Ativa as notificações no aparelho do usuário
// @Description  Guarda o token de push do aparelho em que o usuário está logado no app. Substitui o aparelho anterior e vale enquanto a sessão estiver ativa.
// @Tags         push-notifications
// @Accept       json
// @Security     BearerAuth
// @Param        request body domain.RegisterPushTokenRequest true "Token do aparelho"
// @Success      204 "Aparelho registrado"
// @Failure      400 {object} map[string]string "Token ou plataforma inválidos"
// @Failure      401 {object} map[string]string "Não autorizado"
// @Failure      403 {object} map[string]string "Sessão que não é do aplicativo"
// @Failure      500 {object} map[string]string "Erro interno no servidor"
// @Router       /push-tokens [put]
func (h *Handler) RegisterToken(c *gin.Context) {
	userID, err := uuid.Parse(c.GetString("sub"))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
		return
	}

	var req domain.RegisterPushTokenRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	err = h.service.RegisterToken(c.Request.Context(), userID, c.GetString("aud"), c.GetString("session_id"), req)
	switch {
	case err == nil:
		c.Status(http.StatusNoContent)
	case errors.Is(err, service.ErrInvalidToken):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, service.ErrAppOnly):
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
	default:
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "não foi possível ativar as notificações"})
	}
}
