package handler

import (
	"errors"
	"net/http"

	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/cache"
	"github.com/ProTrack-Solutions/protrack-api/internal/auth/adapters/jwt"
	"github.com/ProTrack-Solutions/protrack-api/internal/goals/domain"
	"github.com/ProTrack-Solutions/protrack-api/internal/goals/service"
	extractorcontext "github.com/ProTrack-Solutions/protrack-api/internal/pkg/extractorContext"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
)

type Handler struct {
	service    *service.Service
	jwtManager *jwt.JWTManager
	blacklist  *cache.TokenBlacklist
}

func NewHandler(service *service.Service, jwtManager *jwt.JWTManager, blacklist *cache.TokenBlacklist) *Handler {
	return &Handler{service: service, jwtManager: jwtManager, blacklist: blacklist}
}

// Mine godoc
// @Summary      Minhas metas e as metas da empresa
// @Description  Metas do mês (padrão: mês atual no fuso da empresa) com realizado calculado a partir das vendas, percentual, quanto falta e projeção.
// @Tags         goals
// @Produce      json
// @Security     BearerAuth
// @Param        month query string false "Mês no formato AAAA-MM"
// @Success      200 {object} domain.MyGoalsResponse
// @Failure      400 {object} map[string]string
// @Router       /goals/me [get]
func (h *Handler) Mine(c *gin.Context) {
	companyID, userID, ok := identity(c)
	if !ok {
		return
	}
	resp, err := h.service.Mine(c.Request.Context(), companyID, userID, c.Query("month"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

// List godoc
// @Summary      Lista as metas do mês (ADMIN)
// @Tags         goals
// @Produce      json
// @Security     BearerAuth
// @Param        month   query string false "Mês no formato AAAA-MM (padrão: mês atual)"
// @Param        scope   query string false "company ou user"
// @Param        user_id query string false "Só metas deste usuário"
// @Success      200 {array} domain.GoalResponse
// @Failure      400 {object} map[string]string
// @Router       /goals [get]
func (h *Handler) List(c *gin.Context) {
	companyID, err := extractorcontext.ExtratorCompanyID(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	filter := domain.ListFilter{Month: c.Query("month"), Scope: c.Query("scope")}
	if raw := c.Query("user_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "user_id inválido"})
			return
		}
		filter.UserID = &id
	}
	resp, err := h.service.List(c.Request.Context(), companyID, filter)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

// UsersProgress godoc
// @Summary      Acompanhamento das metas de todos os usuários (ADMIN)
// @Description  Realizado e metas da empresa e de cada usuário ativo no mês.
// @Tags         goals
// @Produce      json
// @Security     BearerAuth
// @Param        month query string false "Mês no formato AAAA-MM (padrão: mês atual)"
// @Success      200 {object} domain.UsersProgressResponse
// @Failure      400 {object} map[string]string
// @Router       /goals/users [get]
func (h *Handler) UsersProgress(c *gin.Context) {
	companyID, err := extractorcontext.ExtratorCompanyID(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	resp, err := h.service.UsersProgress(c.Request.Context(), companyID, c.Query("month"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

// Get godoc
// @Summary      Detalhe de uma meta (ADMIN)
// @Tags         goals
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "ID da meta"
// @Success      200 {object} domain.GoalResponse
// @Failure      404 {object} map[string]string
// @Router       /goals/{id} [get]
func (h *Handler) Get(c *gin.Context) {
	companyID, err := extractorcontext.ExtratorCompanyID(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	goalID, ok := pathID(c)
	if !ok {
		return
	}
	resp, err := h.service.Get(c.Request.Context(), companyID, goalID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

// Create godoc
// @Summary      Cadastra uma meta mensal (ADMIN)
// @Description  Meta de faturamento (revenue) ou quantidade de vendas (sales_count), da empresa (scope=company) ou de um usuário (scope=user). Uma meta por tipo, escopo/usuário e mês.
// @Tags         goals
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request body domain.CreateGoalRequest true "Meta"
// @Success      201 {object} domain.GoalResponse
// @Failure      400 {object} map[string]string
// @Failure      409 {object} map[string]string "Meta já cadastrada"
// @Failure      422 {object} map[string]string "Usuário não pertence à empresa"
// @Router       /goals [post]
func (h *Handler) Create(c *gin.Context) {
	companyID, adminID, ok := identity(c)
	if !ok {
		return
	}
	var req domain.CreateGoalRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	resp, err := h.service.Create(c.Request.Context(), companyID, adminID, req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, resp)
}

// Update godoc
// @Summary      Altera o valor e a observação de uma meta (ADMIN)
// @Tags         goals
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id      path string                   true "ID da meta"
// @Param        request body domain.UpdateGoalRequest true "Novo valor"
// @Success      200 {object} domain.GoalResponse
// @Failure      400 {object} map[string]string
// @Failure      404 {object} map[string]string
// @Router       /goals/{id} [put]
func (h *Handler) Update(c *gin.Context) {
	companyID, adminID, ok := identity(c)
	if !ok {
		return
	}
	goalID, ok := pathID(c)
	if !ok {
		return
	}
	var req domain.UpdateGoalRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	resp, err := h.service.Update(c.Request.Context(), companyID, adminID, goalID, req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

// Delete godoc
// @Summary      Exclui uma meta (ADMIN)
// @Tags         goals
// @Security     BearerAuth
// @Param        id path string true "ID da meta"
// @Success      204
// @Failure      404 {object} map[string]string
// @Router       /goals/{id} [delete]
func (h *Handler) Delete(c *gin.Context) {
	companyID, err := extractorcontext.ExtratorCompanyID(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	goalID, ok := pathID(c)
	if !ok {
		return
	}
	if err := h.service.Delete(c.Request.Context(), companyID, goalID); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func identity(c *gin.Context) (uuid.UUID, uuid.UUID, bool) {
	companyID, err := extractorcontext.ExtratorCompanyID(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return uuid.Nil, uuid.Nil, false
	}
	userID, err := extractorcontext.ExtratorUserID(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return uuid.Nil, uuid.Nil, false
	}
	return companyID, userID, true
}

func pathID(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id inválido"})
		return uuid.Nil, false
	}
	return id, true
}

func writeError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, domain.ErrGoalNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, domain.ErrGoalAlreadyExists):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	case errors.Is(err, domain.ErrUserNotFound):
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
	case errors.Is(err, domain.ErrInvalidMetric), errors.Is(err, domain.ErrInvalidScope),
		errors.Is(err, domain.ErrInvalidTarget), errors.Is(err, domain.ErrTargetTooLarge),
		errors.Is(err, domain.ErrTargetNotInteger), errors.Is(err, domain.ErrInvalidMonth),
		errors.Is(err, domain.ErrUserRequired), errors.Is(err, domain.ErrUserNotAllowed):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	default:
		log.Error().Err(err).Str("path", c.FullPath()).Msg("erro nas metas")
		c.JSON(http.StatusInternalServerError, gin.H{"error": "erro interno ao processar metas"})
	}
}
