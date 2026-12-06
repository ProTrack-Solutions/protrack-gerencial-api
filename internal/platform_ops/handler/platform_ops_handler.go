// Package handler expõe as operações do painel adm (protrack-adm-web) no grupo
// /platform: empresas, usuários, assinaturas, admins da plataforma, avisos e
// auditoria. Só o token do admin da plataforma (audience "platform", SUPER_ADMIN).
package handler

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/cache"
	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/validate"
	"github.com/ProTrack-Solutions/protrack-api/internal/auth/adapters/jwt"
	"github.com/ProTrack-Solutions/protrack-api/internal/platform_ops/service"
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

// ---------------------------------------------------------------------------
// Utilitários
// ---------------------------------------------------------------------------

func statusFor(err error) int {
	switch {
	case errors.Is(err, service.ErrCompanyNotFound),
		errors.Is(err, service.ErrUserNotFound),
		errors.Is(err, service.ErrSubscriptionNotFound),
		errors.Is(err, service.ErrPlanNotFound),
		errors.Is(err, service.ErrAdminNotFound),
		errors.Is(err, service.ErrAnnouncementNotFound):
		return http.StatusNotFound
	case errors.Is(err, service.ErrEmailInUse),
		errors.Is(err, service.ErrUsernameInUse),
		errors.Is(err, service.ErrDocumentInUse),
		errors.Is(err, service.ErrActiveStripeBilling),
		errors.Is(err, service.ErrLastCompanyAdmin),
		errors.Is(err, service.ErrLastPlatformAdmin),
		errors.Is(err, service.ErrSelfAdmin),
		errors.Is(err, service.ErrSubscriptionEnded):
		return http.StatusConflict
	case errors.Is(err, service.ErrInvalidStatus),
		errors.Is(err, service.ErrInvalidRole),
		errors.Is(err, service.ErrInvalidDate),
		errors.Is(err, service.ErrDateInPast),
		errors.Is(err, service.ErrInvalidEmail),
		errors.Is(err, service.ErrInvalidAnnouncement),
		errors.Is(err, service.ErrRequired),
		errors.Is(err, validate.ErrInvalidDocument),
		errors.Is(err, validate.ErrInvalidCPF),
		errors.Is(err, validate.ErrInvalidCNPJ),
		errors.Is(err, validate.ErrPasswordTooShort),
		errors.Is(err, validate.ErrPasswordWeak):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

func fail(c *gin.Context, err error) {
	status := statusFor(err)
	if status == http.StatusInternalServerError {
		log.Error().Err(err).Str("path", c.FullPath()).Msg("erro no painel da plataforma")
		// Erros do Stripe e do banco podem ter detalhes internos, mas o painel é
		// só da equipe: a mensagem ajuda mais do que atrapalha.
	}
	c.JSON(status, gin.H{"error": err.Error()})
}

func idParam(c *gin.Context, msg string) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return uuid.Nil, false
	}
	return id, true
}

func actorID(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.GetString("sub"))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
		return uuid.Nil, false
	}
	return id, true
}

func bind(c *gin.Context, v any) bool {
	if err := c.ShouldBindJSON(v); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "corpo da requisição inválido: " + err.Error()})
		return false
	}
	return true
}

// listParams lê search/status/page/per_page. Sem page, devolve tudo (até 1000).
func listParams(c *gin.Context) service.ListParams {
	p := service.ListParams{
		Search: c.Query("search"),
		Status: c.Query("status"),
	}
	if v := c.Query("page"); v != "" {
		p.Paginate = true
		p.Page, _ = strconv.Atoi(v)
	}
	if v := c.Query("per_page"); v != "" {
		p.Paginate = true
		p.PerPage, _ = strconv.Atoi(v)
	}
	return p
}

// ---------------------------------------------------------------------------
// Empresas
// ---------------------------------------------------------------------------

// ListCompanies godoc
// @Summary  Lista empresas (filtros search, status, plan_id; paginação page/per_page)
// @Tags     platform
// @Produce  json
// @Router   /platform/companies [get]
func (h *Handler) ListCompanies(c *gin.Context) {
	p := listParams(c)
	p.PlanID = c.Query("plan_id")
	companies, total, page, perPage, err := h.service.ListCompanies(c.Request.Context(), p)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"companies": companies, "total": total, "page": page, "per_page": perPage})
}

// CountCompanies godoc
// @Summary  Total de empresas não removidas
// @Tags     platform
// @Router   /platform/companies/count [get]
func (h *Handler) CountCompanies(c *gin.Context) {
	n, err := h.service.CountCompanies(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"companies": n})
}

// GetCompany godoc
// @Summary  Busca uma empresa
// @Tags     platform
// @Router   /platform/companies/{id} [get]
func (h *Handler) GetCompany(c *gin.Context) {
	id, ok := idParam(c, "ID da empresa inválido")
	if !ok {
		return
	}
	company, err := h.service.GetCompany(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, company)
}

// CreateCompany godoc
// @Summary  Cria empresa + usuário ADMIN + assinatura manual até period_end
// @Tags     platform
// @Router   /platform/companies [post]
func (h *Handler) CreateCompany(c *gin.Context) {
	var req service.CreateCompanyRequest
	if !bind(c, &req) {
		return
	}
	id, err := h.service.CreateCompany(c.Request.Context(), req)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"company_id": id})
}

// UpdateCompany godoc
// @Summary  Edita os dados cadastrais da empresa
// @Tags     platform
// @Router   /platform/companies/{id} [put]
func (h *Handler) UpdateCompany(c *gin.Context) {
	id, ok := idParam(c, "ID da empresa inválido")
	if !ok {
		return
	}
	var req service.UpdateCompanyRequest
	if !bind(c, &req) {
		return
	}
	company, err := h.service.UpdateCompany(c.Request.Context(), id, req)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"company": company})
}

// DeleteCompany godoc
// @Summary  Remove a empresa e os usuários dela (recusa com cobrança ativa no Stripe)
// @Tags     platform
// @Router   /platform/companies/{id} [delete]
func (h *Handler) DeleteCompany(c *gin.Context) {
	id, ok := idParam(c, "ID da empresa inválido")
	if !ok {
		return
	}
	if err := h.service.DeleteCompany(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// SetCompanyStatus godoc
// @Summary  Ativa ou desativa a empresa (desativar derruba as sessões dos usuários)
// @Tags     platform
// @Router   /platform/companies/status [post]
func (h *Handler) SetCompanyStatus(c *gin.Context) {
	var req struct {
		ID     string `json:"id" binding:"required"`
		Status string `json:"status" binding:"required"`
	}
	if !bind(c, &req) {
		return
	}
	id, err := uuid.Parse(req.ID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID da empresa inválido"})
		return
	}
	n, err := h.service.SetCompanyStatus(c.Request.Context(), id, req.Status)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"count": n})
}

// ListCompanyUsers godoc
// @Summary  Usuários da empresa
// @Tags     platform
// @Router   /platform/companies/{id}/users [get]
func (h *Handler) ListCompanyUsers(c *gin.Context) {
	id, ok := idParam(c, "ID da empresa inválido")
	if !ok {
		return
	}
	users, err := h.service.ListCompanyUsers(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"users": users})
}

// CompanyUsage godoc
// @Summary  Uso da empresa comparado aos limites do plano
// @Tags     platform
// @Router   /platform/companies/{id}/usage [get]
func (h *Handler) CompanyUsage(c *gin.Context) {
	id, ok := idParam(c, "ID da empresa inválido")
	if !ok {
		return
	}
	usage, err := h.service.CompanyUsage(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, usage)
}

// ListCompanyInvoices godoc
// @Summary  Faturas da assinatura da empresa
// @Tags     platform
// @Router   /platform/companies/{id}/invoices [get]
func (h *Handler) ListCompanyInvoices(c *gin.Context) {
	id, ok := idParam(c, "ID da empresa inválido")
	if !ok {
		return
	}
	invoices, err := h.service.ListCompanyInvoices(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"invoices": invoices})
}

// ---------------------------------------------------------------------------
// Assinaturas
// ---------------------------------------------------------------------------

// GetCompanySubscription godoc
// @Summary  Assinatura da empresa (404 se não tiver)
// @Tags     platform
// @Router   /platform/companies/{id}/subscription [get]
func (h *Handler) GetCompanySubscription(c *gin.Context) {
	id, ok := idParam(c, "ID da empresa inválido")
	if !ok {
		return
	}
	sub, err := h.service.GetCompanySubscription(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"subscription": sub})
}

// ChangeCompanyPlan godoc
// @Summary  Troca o plano da assinatura (no Stripe primeiro, quando houver)
// @Tags     platform
// @Router   /platform/companies/{id}/subscription/plan [put]
func (h *Handler) ChangeCompanyPlan(c *gin.Context) {
	id, ok := idParam(c, "ID da empresa inválido")
	if !ok {
		return
	}
	var req struct {
		PlanID string `json:"plan_id" binding:"required"`
	}
	if !bind(c, &req) {
		return
	}
	if err := h.service.ChangePlan(c.Request.Context(), id, req.PlanID); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// CancelCompanySubscription godoc
// @Summary  Cancela a assinatura agora ou no fim do período
// @Tags     platform
// @Router   /platform/companies/{id}/subscription/cancel [post]
func (h *Handler) CancelCompanySubscription(c *gin.Context) {
	id, ok := idParam(c, "ID da empresa inválido")
	if !ok {
		return
	}
	var req struct {
		AtPeriodEnd bool `json:"at_period_end"`
	}
	if !bind(c, &req) {
		return
	}
	if err := h.service.CancelSubscription(c.Request.Context(), id, req.AtPeriodEnd); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ExtendCompanySubscription godoc
// @Summary  Libera acesso sem cobrança até a data (no Stripe vira teste grátis)
// @Tags     platform
// @Router   /platform/companies/{id}/subscription/extend [post]
func (h *Handler) ExtendCompanySubscription(c *gin.Context) {
	id, ok := idParam(c, "ID da empresa inválido")
	if !ok {
		return
	}
	var req struct {
		Until string `json:"until" binding:"required"`
	}
	if !bind(c, &req) {
		return
	}
	if err := h.service.ExtendSubscription(c.Request.Context(), id, req.Until); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ListSubscriptions godoc
// @Summary  Todas as assinaturas com empresa e plano
// @Tags     platform
// @Router   /platform/subscriptions [get]
func (h *Handler) ListSubscriptions(c *gin.Context) {
	subs, err := h.service.ListSubscriptions(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"subscriptions": subs})
}

// ---------------------------------------------------------------------------
// Usuários
// ---------------------------------------------------------------------------

// ListUsers godoc
// @Summary  Usuários de todas as empresas (filtros search, status, company_id; paginação page/per_page)
// @Tags     platform
// @Router   /platform/users [get]
func (h *Handler) ListUsers(c *gin.Context) {
	p := listParams(c)
	p.Company = c.Query("company_id")
	users, total, page, perPage, err := h.service.ListUsers(c.Request.Context(), p)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"users": users, "total": total, "page": page, "per_page": perPage})
}

// CountUsers godoc
// @Summary  Total de usuários não removidos
// @Tags     platform
// @Router   /platform/users/count [get]
func (h *Handler) CountUsers(c *gin.Context) {
	n, err := h.service.CountUsers(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"users": n})
}

// GetUser godoc
// @Summary  Busca um usuário
// @Tags     platform
// @Router   /platform/users/{id} [get]
func (h *Handler) GetUser(c *gin.Context) {
	id, ok := idParam(c, "ID do usuário inválido")
	if !ok {
		return
	}
	user, err := h.service.GetUser(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"user": user})
}

// UpdateUser godoc
// @Summary  Edita nome, e-mail e usuário
// @Tags     platform
// @Router   /platform/users/{id} [put]
func (h *Handler) UpdateUser(c *gin.Context) {
	id, ok := idParam(c, "ID do usuário inválido")
	if !ok {
		return
	}
	var req service.UpdateUserRequest
	if !bind(c, &req) {
		return
	}
	user, err := h.service.UpdateUser(c.Request.Context(), id, req)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"user": user})
}

// DeleteUser godoc
// @Summary  Remove o usuário
// @Tags     platform
// @Router   /platform/users/{id} [delete]
func (h *Handler) DeleteUser(c *gin.Context) {
	id, ok := idParam(c, "ID do usuário inválido")
	if !ok {
		return
	}
	if err := h.service.DeleteUser(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// SetUserStatus godoc
// @Summary  Ativa ou desativa o usuário
// @Tags     platform
// @Router   /platform/users/{id}/status [put]
func (h *Handler) SetUserStatus(c *gin.Context) {
	id, ok := idParam(c, "ID do usuário inválido")
	if !ok {
		return
	}
	var req struct {
		Status string `json:"status" binding:"required"`
	}
	if !bind(c, &req) {
		return
	}
	if err := h.service.SetUserStatus(c.Request.Context(), id, req.Status); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// SetUserRole godoc
// @Summary  Troca o papel (ADMIN/USER) e derruba as sessões
// @Tags     platform
// @Router   /platform/users/{id}/role [put]
func (h *Handler) SetUserRole(c *gin.Context) {
	id, ok := idParam(c, "ID do usuário inválido")
	if !ok {
		return
	}
	var req struct {
		Role string `json:"role" binding:"required"`
	}
	if !bind(c, &req) {
		return
	}
	if err := h.service.SetUserRole(c.Request.Context(), id, req.Role); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// RevokeUserSessions godoc
// @Summary  Desconecta o usuário do web e do app
// @Tags     platform
// @Router   /platform/users/{id}/revoke-sessions [post]
func (h *Handler) RevokeUserSessions(c *gin.Context) {
	id, ok := idParam(c, "ID do usuário inválido")
	if !ok {
		return
	}
	if err := h.service.RevokeUserSessions(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// SendPasswordReset godoc
// @Summary  Envia o e-mail de redefinição de senha
// @Tags     platform
// @Router   /platform/users/{id}/password-reset [post]
func (h *Handler) SendPasswordReset(c *gin.Context) {
	id, ok := idParam(c, "ID do usuário inválido")
	if !ok {
		return
	}
	email, err := h.service.SendPasswordReset(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"email": email})
}

// ---------------------------------------------------------------------------
// Admins da plataforma
// ---------------------------------------------------------------------------

// ListAdmins godoc
// @Summary  Admins da plataforma
// @Tags     platform
// @Router   /platform/admins [get]
func (h *Handler) ListAdmins(c *gin.Context) {
	admins, err := h.service.ListAdmins(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"admins": admins})
}

// CreateAdmin godoc
// @Summary  Cria um admin da plataforma
// @Tags     platform
// @Router   /platform/admins [post]
func (h *Handler) CreateAdmin(c *gin.Context) {
	var req service.CreateAdminRequest
	if !bind(c, &req) {
		return
	}
	admin, err := h.service.CreateAdmin(c.Request.Context(), req)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"admin": admin})
}

// SetAdminStatus godoc
// @Summary  Ativa ou desativa um admin (desativar derruba o acesso na hora)
// @Tags     platform
// @Router   /platform/admins/{id}/status [put]
func (h *Handler) SetAdminStatus(c *gin.Context) {
	actor, ok := actorID(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "ID do admin inválido")
	if !ok {
		return
	}
	var req struct {
		Status string `json:"status" binding:"required"`
	}
	if !bind(c, &req) {
		return
	}
	if err := h.service.SetAdminStatus(c.Request.Context(), actor, id, req.Status); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ---------------------------------------------------------------------------
// Avisos
// ---------------------------------------------------------------------------

// ListAnnouncements godoc
// @Summary  Avisos publicados pelo painel
// @Tags     platform
// @Router   /platform/announcements [get]
func (h *Handler) ListAnnouncements(c *gin.Context) {
	list, err := h.service.ListAnnouncements(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"announcements": list})
}

// CreateAnnouncement godoc
// @Summary  Publica um aviso para uma empresa ou, sem company_id, para todas
// @Tags     platform
// @Router   /platform/announcements [post]
func (h *Handler) CreateAnnouncement(c *gin.Context) {
	actor, ok := actorID(c)
	if !ok {
		return
	}
	var req service.CreateAnnouncementRequest
	if !bind(c, &req) {
		return
	}
	id, err := h.service.CreateAnnouncement(c.Request.Context(), actor, req)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"id": id})
}

// DeleteAnnouncement godoc
// @Summary  Remove o aviso (e as cópias, se foi para todas)
// @Tags     platform
// @Router   /platform/announcements/{id} [delete]
func (h *Handler) DeleteAnnouncement(c *gin.Context) {
	actor, ok := actorID(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "ID do aviso inválido")
	if !ok {
		return
	}
	if err := h.service.DeleteAnnouncement(c.Request.Context(), actor, id); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ---------------------------------------------------------------------------
// Auditoria
// ---------------------------------------------------------------------------

// ListAuditLog godoc
// @Summary  Histórico de alterações do painel (filtros target_id, actor_id; cursor before)
// @Tags     platform
// @Router   /platform/audit-log [get]
func (h *Handler) ListAuditLog(c *gin.Context) {
	limit, _ := strconv.Atoi(c.Query("limit"))
	entries, next, err := h.service.ListAuditLog(c.Request.Context(), service.AuditFilter{
		TargetID: c.Query("target_id"),
		ActorID:  c.Query("actor_id"),
		Before:   c.Query("before"),
		Limit:    limit,
	})
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"entries": entries, "next_before": next})
}
