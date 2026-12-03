package handler

import (
	"errors"
	"net/http"

	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/cache"
	"github.com/ProTrack-Solutions/protrack-api/internal/auth/adapters/jwt"
	"github.com/ProTrack-Solutions/protrack-api/internal/plan_invites/domain"
	"github.com/ProTrack-Solutions/protrack-api/internal/plan_invites/service"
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

// StatusFor converte os erros de convite em status HTTP. Usado também pelo cadastro.
func StatusFor(err error) int {
	switch {
	case errors.Is(err, service.ErrInviteNotFound), errors.Is(err, service.ErrPlanNotFound):
		return http.StatusNotFound
	case errors.Is(err, service.ErrInviteUnavailable):
		return http.StatusGone
	case errors.Is(err, service.ErrPlanInactive),
		errors.Is(err, domain.ErrInvalidMaxUses),
		errors.Is(err, domain.ErrExpiresInThePast):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

// CreatePlanInvite godoc
// @Summary      Gera um link de assinatura para um plano
// @Description  O link leva o cliente ao cadastro já com o plano aplicado e pode ser usado até max_uses vezes (padrão 1).
// @Tags         plan-invites
// @Accept       json
// @Produce      json
// @Param        invite body domain.CreatePlanInviteRequest true "Convite"
// @Success      201 {object} domain.PlanInviteResponse
// @Failure      400 {object} map[string]string "Requisição inválida ou plano desativado"
// @Failure      404 {object} map[string]string "Plano não encontrado"
// @Failure      500 {object} map[string]string "Erro interno do servidor"
// @Router       /platform/plan-invites [post]
func (h *Handler) CreatePlanInvite(c *gin.Context) {
	var req domain.CreatePlanInviteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	res, err := h.service.Create(c.Request.Context(), req)
	if err != nil {
		c.JSON(StatusFor(err), gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, res)
}

// ListPlanInvites godoc
// @Summary      Lista os links de assinatura
// @Tags         plan-invites
// @Produce      json
// @Param        plan_id query string false "Filtra por plano"
// @Success      200 {array} domain.PlanInviteResponse
// @Failure      400 {object} map[string]string "plan_id inválido"
// @Failure      500 {object} map[string]string "Erro interno do servidor"
// @Router       /platform/plan-invites [get]
func (h *Handler) ListPlanInvites(c *gin.Context) {
	var planID *uuid.UUID
	if raw := c.Query("plan_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "plan_id inválido"})
			return
		}
		planID = &id
	}

	res, err := h.service.List(c.Request.Context(), planID)
	if err != nil {
		c.JSON(StatusFor(err), gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, res)
}

// RevokePlanInvite godoc
// @Summary      Revoga um link de assinatura
// @Tags         plan-invites
// @Param        id path string true "ID do convite"
// @Success      204
// @Failure      400 {object} map[string]string "ID inválido"
// @Failure      404 {object} map[string]string "Convite não encontrado ou já revogado"
// @Failure      500 {object} map[string]string "Erro interno do servidor"
// @Router       /platform/plan-invites/{id}/revoke [patch]
func (h *Handler) RevokePlanInvite(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID do convite inválido"})
		return
	}

	if err := h.service.Revoke(c.Request.Context(), id); err != nil {
		c.JSON(StatusFor(err), gin.H{"error": err.Error()})
		return
	}

	c.Status(http.StatusNoContent)
}

// GetPublicPlanInvite godoc
// @Summary      Busca o plano de um link de assinatura
// @Description  Rota pública usada pela tela de cadastro ao abrir o link.
// @Tags         plan-invites
// @Produce      json
// @Param        token path string true "Token do convite"
// @Success      200 {object} domain.PublicPlanInviteResponse
// @Failure      404 {object} map[string]string "Link não encontrado"
// @Failure      410 {object} map[string]string "Link expirado, revogado ou já utilizado"
// @Failure      500 {object} map[string]string "Erro interno do servidor"
// @Router       /plan-invites/{token} [get]
func (h *Handler) GetPublicPlanInvite(c *gin.Context) {
	res, err := h.service.GetPublic(c.Request.Context(), c.Param("token"))
	if err != nil {
		c.JSON(StatusFor(err), gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, res)
}
