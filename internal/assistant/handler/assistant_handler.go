package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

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

	resp, err := h.service.Chat(c.Request.Context(), companyId, userID(c), req)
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

// ChatStream godoc
// @Summary      Pergunta à Bia com resposta em streaming (SSE)
// @Description  Mesmo corpo do /assistant/chat, mas responde em Server-Sent Events conforme a IA trabalha. Eventos: "tool" (ferramenta consultada), "delta" (pedaço do texto), "reset" (descartar o texto parcial), "done" (resposta completa, mesmo formato do /assistant/chat) e "error". Comentários ": ping" mantêm a conexão viva enquanto o modelo pensa.
// @Tags         assistant
// @Accept       json
// @Produce      text/event-stream
// @Security     BearerAuth
// @Param        body body domain.ChatRequest true "Histórico da conversa; a última mensagem deve ser do usuário"
// @Success      200 {string} string "text/event-stream"
// @Failure      400 {object} map[string]string "Conversa inválida"
// @Failure      401 {object} map[string]string "Não autorizado"
// @Router       /assistant/chat/stream [post]
func (h *Handler) ChatStream(c *gin.Context) {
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

	w := c.Writer
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no") // nginx não segura o streaming
	w.WriteHeader(http.StatusOK)
	w.Flush()

	// Eventos e pings saem de goroutines diferentes: um mutex por escrita
	var mu sync.Mutex
	write := func(raw string) {
		mu.Lock()
		defer mu.Unlock()
		_, _ = w.WriteString(raw)
		w.Flush()
	}
	send := func(ev domain.StreamEvent) {
		data, err := json.Marshal(ev)
		if err != nil {
			return
		}
		write(fmt.Sprintf("event: %s\ndata: %s\n\n", ev.Type, data))
	}

	ctx, stopPing := context.WithCancel(c.Request.Context())
	defer stopPing()
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				write(": ping\n\n")
			}
		}
	}()

	resp, err := h.service.ChatStream(c.Request.Context(), companyId, userID(c), req, send)
	stopPing()
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return // o usuário cancelou ou fechou a tela
		}
		msg := "erro interno"
		switch {
		case errors.Is(err, domain.ErrInvalidChat),
			errors.Is(err, domain.ErrAssistantBusy),
			errors.Is(err, domain.ErrAssistantUnavailable):
			msg = err.Error()
		default:
			log.Error().Err(err).Msg("assistant: erro no streaming")
		}
		send(domain.StreamEvent{Type: domain.EventError, Error: msg})
		return
	}
	send(domain.StreamEvent{Type: domain.EventDone, Response: &resp})
}

// userID quem está perguntando (claim "sub"). Sem ele a pergunta é respondida
// do mesmo jeito, só não fica ligada a um usuário no registro.
func userID(c *gin.Context) uuid.UUID {
	id, err := uuid.Parse(c.GetString("sub"))
	if err != nil {
		return uuid.Nil
	}
	return id
}

// Feedback godoc
// @Summary      Avalia uma resposta da Bia (👍/👎)
// @Description  Grava a avaliação de uma resposta, com comentário opcional. Só quem fez a pergunta pode avaliar; avaliar de novo troca o voto. O id vem em interaction_id da resposta do chat.
// @Tags         assistant
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id   path string                 true "interaction_id da resposta"
// @Param        body body domain.FeedbackRequest true "rating: up ou down"
// @Success      204
// @Failure      400 {object} map[string]string "Dados inválidos"
// @Failure      401 {object} map[string]string "Não autorizado"
// @Failure      404 {object} map[string]string "Resposta não encontrada"
// @Router       /assistant/interactions/{id}/feedback [post]
func (h *Handler) Feedback(c *gin.Context) {
	companyIdAny, exists := c.Get("company_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	user := userID(c)
	if user == uuid.Nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	interactionID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id inválido"})
		return
	}
	var req domain.FeedbackRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if err := h.service.Feedback(c.Request.Context(), companyIdAny.(uuid.UUID), user, interactionID, req); err != nil {
		if errors.Is(err, domain.ErrInteractionNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		log.Error().Err(err).Msg("assistant: erro ao gravar feedback")
		c.JSON(http.StatusInternalServerError, gin.H{"error": "erro interno"})
		return
	}
	c.Status(http.StatusNoContent)
}
