package handler

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/cache"
	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/http/middleware"
	"github.com/ProTrack-Solutions/protrack-api/internal/auth/adapters/jwt"
	"github.com/ProTrack-Solutions/protrack-api/internal/privacy/service"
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
	me := r.Group("/me")
	me.Use(middleware.AuthMiddleware(h.jwtManager, h.blacklist))
	{
		me.GET("/data-export", h.ExportMyData)
	}
}

// ExportMyData godoc
// @Summary      Exporta os dados pessoais do usuário logado (LGPD)
// @Tags         privacy
// @Produce      json
// @Security     BearerAuth
// @Success      200 {object} domain.DataExport
// @Failure      401 {object} map[string]string
// @Failure      404 {object} map[string]string
// @Router       /me/data-export [get]
func (h *Handler) ExportMyData(c *gin.Context) {
	sub, _ := c.Get("sub")
	idStr, _ := sub.(string)
	userID, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
		return
	}

	export, err := h.service.ExportUserData(c.Request.Context(), userID)
	if err != nil {
		if errors.Is(err, service.ErrUserNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "erro ao exportar os dados"})
		return
	}

	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="meus-dados-protrack-%s.json"`, export.GeneratedAt.Format("2006-01-02")))
	c.Header("Cache-Control", "no-store")
	c.IndentedJSON(http.StatusOK, export)
}
