package handler

import (
	"errors"
	"net/http"

	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/cache"
	"github.com/ProTrack-Solutions/protrack-api/internal/assistant/domain"
	"github.com/ProTrack-Solutions/protrack-api/internal/assistant/service"
	"github.com/ProTrack-Solutions/protrack-api/internal/auth/adapters/jwt"
	departmentModulesDomain "github.com/ProTrack-Solutions/protrack-api/internal/department_modules/domain"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
)

type Handler struct {
	jwtManager *jwt.JWTManager
	blacklist  *cache.TokenBlacklist
	service    *service.Service
	queries    departmentModulesDomain.ServiceInterface
}

func NewHandler(service *service.Service, jwtManager *jwt.JWTManager, blacklist *cache.TokenBlacklist, queries departmentModulesDomain.ServiceInterface) *Handler {
	return &Handler{
		service:    service,
		jwtManager: jwtManager,
		blacklist:  blacklist,
		queries:    queries,
	}
}

// Chat godoc
// @Summary      Pergunta ao assistente gerencial (IA)
// @Description  Envia o histórico da conversa (stateless: o front guarda e reenvia) e recebe a resposta da IA. A IA escolhe quais consultas fazer (relatórios, estoque baixo, projeção de vendas); os dados são sempre da empresa do token. Pode levar de alguns segundos a mais de um minuto.
// @Tags         assistant
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body body domain.ChatRequest true "Histórico da conversa; a última mensagem deve ser do usuário"
// @Success      200 {object} domain.ChatResponse
// @Failure      400 {object} map[string]string "Conversa inválida"
// @Failure      401 {object} map[string]string "Não autorizado"
// @Failure      503 {object} map[string]string "Assistente ocupado ou indisponível"
// @Failure      500 {object} map[string]string "Erro interno"
// @Router       /assistant/chat [post]
func (h *Handler) Chat(c *gin.Context) {
	companyIdAny, exists := c.Get("company_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	companyId := companyIdAny.(uuid.UUID)

	var req domain.ChatRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	resp, err := h.service.Chat(c.Request.Context(), companyId, req)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrInvalidChat):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		case errors.Is(err, domain.ErrAssistantBusy), errors.Is(err, domain.ErrAssistantUnavailable):
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
		default:
			log.Error().Err(err).Msg("assistant: erro ao responder")
			c.JSON(http.StatusInternalServerError, gin.H{"error": "erro interno"})
		}
		return
	}

	c.JSON(http.StatusOK, resp)
}
