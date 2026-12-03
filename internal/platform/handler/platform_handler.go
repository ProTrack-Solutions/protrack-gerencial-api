package handler

import (
	"errors"
	"net/http"

	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/cache"
	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/http/middleware"
	"github.com/ProTrack-Solutions/protrack-api/internal/auth/adapters/jwt"
	planFeaturesDomain "github.com/ProTrack-Solutions/protrack-api/internal/plan_features/domain"
	plansDomain "github.com/ProTrack-Solutions/protrack-api/internal/plans/domain"
	"github.com/ProTrack-Solutions/protrack-api/internal/platform/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// Handler expõe o grupo /platform usado pelo painel adm (protrack-adm-web).
// Só o token do admin da plataforma (audience "platform", papel SUPER_ADMIN).
type Handler struct {
	service    *service.Service
	jwtManager *jwt.JWTManager
	blacklist  *cache.TokenBlacklist
}

func NewHandler(service *service.Service, jwtManager *jwt.JWTManager, blacklist *cache.TokenBlacklist) *Handler {
	return &Handler{service: service, jwtManager: jwtManager, blacklist: blacklist}
}

func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	platform := r.Group("/platform")
	platform.Use(middleware.PlatformAuthMiddleware(h.jwtManager, h.blacklist))
	platform.Use(middleware.RequireRole("SUPER_ADMIN"))
	{
		platform.GET("/me", h.Me)

		plans := platform.Group("/plans")
		plans.GET("", h.ListPlans)
		plans.POST("", h.CreatePlan)
		plans.GET("/:id", h.GetPlan)
		plans.PUT("/:id", h.UpdatePlan)
		plans.PATCH("/:id/active", h.TogglePlanActive)
		plans.GET("/:id/features", h.ListFeatures)
		plans.POST("/:id/features", h.CreateFeature)
		plans.PUT("/:id/features/:featureId", h.UpdateFeature)
		plans.DELETE("/:id/features/:featureId", h.DeleteFeature)
	}
}

func statusFor(err error) int {
	switch {
	case errors.Is(err, service.ErrAdminNotFound),
		errors.Is(err, service.ErrPlanNotFound),
		errors.Is(err, service.ErrFeatureNotFound):
		return http.StatusNotFound
	case errors.Is(err, plansDomain.ErrOriginalPriceNotGreater),
		errors.Is(err, plansDomain.ErrInvalidTrialDays):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

func fail(c *gin.Context, err error) {
	c.JSON(statusFor(err), gin.H{"error": err.Error()})
}

func uuidParam(c *gin.Context, name, msg string) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param(name))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return uuid.Nil, false
	}
	return id, true
}

// Me godoc
// @Summary  Admin da plataforma logado
// @Tags     platform
// @Produce  json
// @Success  200 {object} service.Admin
// @Router   /platform/me [get]
func (h *Handler) Me(c *gin.Context) {
	adminID, err := uuid.Parse(c.GetString("sub"))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
		return
	}
	admin, err := h.service.Me(c.Request.Context(), adminID)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, admin)
}

// ListPlans godoc
// @Summary  Lista todos os planos (inclusive desativados e privados)
// @Tags     platform
// @Produce  json
// @Success  200 {array} plansDomain.PlanResponse
// @Router   /platform/plans [get]
func (h *Handler) ListPlans(c *gin.Context) {
	plans, err := h.service.ListPlans(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, plans)
}

// GetPlan godoc
// @Summary  Busca um plano
// @Tags     platform
// @Produce  json
// @Param    id path string true "ID do plano"
// @Success  200 {object} plansDomain.PlanResponse
// @Router   /platform/plans/{id} [get]
func (h *Handler) GetPlan(c *gin.Context) {
	id, ok := uuidParam(c, "id", "ID do plano inválido")
	if !ok {
		return
	}
	plan, err := h.service.GetPlan(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, plan)
}

// CreatePlan godoc
// @Summary  Cria um plano (também no Stripe)
// @Tags     platform
// @Accept   json
// @Param    plan body plansDomain.CreatePlanRequest true "Plano"
// @Success  201
// @Router   /platform/plans [post]
func (h *Handler) CreatePlan(c *gin.Context) {
	var req plansDomain.CreatePlanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := h.service.CreatePlan(c.Request.Context(), req); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusCreated)
}

// UpdatePlan godoc
// @Summary  Atualiza um plano
// @Tags     platform
// @Accept   json
// @Param    id path string true "ID do plano"
// @Param    plan body plansDomain.UpdatePlanParams true "Plano"
// @Success  200
// @Router   /platform/plans/{id} [put]
func (h *Handler) UpdatePlan(c *gin.Context) {
	id, ok := uuidParam(c, "id", "ID do plano inválido")
	if !ok {
		return
	}
	var req plansDomain.UpdatePlanParams
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := h.service.UpdatePlan(c.Request.Context(), id, req); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusOK)
}

// TogglePlanActive godoc
// @Summary  Ativa ou desativa um plano
// @Tags     platform
// @Param    id path string true "ID do plano"
// @Param    active query boolean true "Ativo"
// @Success  200
// @Router   /platform/plans/{id}/active [patch]
func (h *Handler) TogglePlanActive(c *gin.Context) {
	id, ok := uuidParam(c, "id", "ID do plano inválido")
	if !ok {
		return
	}
	if err := h.service.TogglePlanActive(c.Request.Context(), id, c.Query("active") == "true"); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusOK)
}

// ListFeatures godoc
// @Summary  Recursos de um plano
// @Tags     platform
// @Produce  json
// @Param    id path string true "ID do plano"
// @Router   /platform/plans/{id}/features [get]
func (h *Handler) ListFeatures(c *gin.Context) {
	id, ok := uuidParam(c, "id", "ID do plano inválido")
	if !ok {
		return
	}
	features, err := h.service.ListFeatures(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"features": features})
}

// CreateFeature godoc
// @Summary  Adiciona um recurso ao plano
// @Tags     platform
// @Accept   json
// @Param    id path string true "ID do plano"
// @Param    feature body planFeaturesDomain.CreatePlanFeatureRequest true "Recurso"
// @Router   /platform/plans/{id}/features [post]
func (h *Handler) CreateFeature(c *gin.Context) {
	id, ok := uuidParam(c, "id", "ID do plano inválido")
	if !ok {
		return
	}
	req, ok := bindFeature(c)
	if !ok {
		return
	}
	feature, err := h.service.CreateFeature(c.Request.Context(), id, req)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"feature": feature})
}

// UpdateFeature godoc
// @Summary  Edita um recurso do plano
// @Tags     platform
// @Accept   json
// @Param    id path string true "ID do plano"
// @Param    featureId path string true "ID do recurso"
// @Param    feature body planFeaturesDomain.CreatePlanFeatureRequest true "Recurso"
// @Router   /platform/plans/{id}/features/{featureId} [put]
func (h *Handler) UpdateFeature(c *gin.Context) {
	id, ok := uuidParam(c, "id", "ID do plano inválido")
	if !ok {
		return
	}
	featureID, ok := uuidParam(c, "featureId", "ID do recurso inválido")
	if !ok {
		return
	}
	req, ok := bindFeature(c)
	if !ok {
		return
	}
	feature, err := h.service.UpdateFeature(c.Request.Context(), id, featureID, req)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"feature": feature})
}

// DeleteFeature godoc
// @Summary  Remove um recurso do plano
// @Tags     platform
// @Param    id path string true "ID do plano"
// @Param    featureId path string true "ID do recurso"
// @Success  204
// @Router   /platform/plans/{id}/features/{featureId} [delete]
func (h *Handler) DeleteFeature(c *gin.Context) {
	id, ok := uuidParam(c, "id", "ID do plano inválido")
	if !ok {
		return
	}
	featureID, ok := uuidParam(c, "featureId", "ID do recurso inválido")
	if !ok {
		return
	}
	if err := h.service.DeleteFeature(c.Request.Context(), id, featureID); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func bindFeature(c *gin.Context) (planFeaturesDomain.CreatePlanFeatureRequest, bool) {
	var req planFeaturesDomain.CreatePlanFeatureRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return req, false
	}
	if req.Name == "" || req.FeatureKey == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "nome e chave do recurso são obrigatórios"})
		return req, false
	}
	return req, true
}
