package handler

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/cache"
	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/http/middleware"
	"github.com/ProTrack-Solutions/protrack-api/internal/auth/adapters/jwt"
	departmentModulesDomain "github.com/ProTrack-Solutions/protrack-api/internal/department_modules/domain"
	extractorcontext "github.com/ProTrack-Solutions/protrack-api/internal/pkg/extractorContext"
	"github.com/ProTrack-Solutions/protrack-api/internal/whatsapp_automations/domain"
	"github.com/ProTrack-Solutions/protrack-api/internal/whatsapp_automations/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type Handler struct {
	service    *service.Service
	jwtManager *jwt.JWTManager
	blacklist  *cache.TokenBlacklist
	queries    departmentModulesDomain.ServiceInterface
}

func NewHandler(service *service.Service, jwtManager *jwt.JWTManager, blacklist *cache.TokenBlacklist, queries departmentModulesDomain.ServiceInterface) *Handler {
	return &Handler{service: service, jwtManager: jwtManager, blacklist: blacklist, queries: queries}
}

func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	// Painel adm (protrack-adm-web): catálogo de templates da ProTrack.
	platform := r.Group("/platform/whatsapp-templates")
	platform.Use(middleware.PlatformAuthMiddleware(h.jwtManager, h.blacklist))
	platform.Use(middleware.RequireRole("SUPER_ADMIN"))
	{
		platform.GET("", h.ListPlatformTemplates)
		platform.GET("/variables", h.ListVariables)
		platform.POST("", h.CreatePlatformTemplate)
		platform.PUT("/:id", h.UpdatePlatformTemplate)
		platform.PATCH("/:id/active", h.SetPlatformTemplateActive)
		platform.POST("/:id/sync", h.SyncPlatformTemplate)
	}

	// Empresa: disparos automáticos. ADMIN com o módulo de WhatsApp.
	automations := r.Group("/whatsapp-automations")
	automations.Use(middleware.AuthMiddleware(h.jwtManager, h.blacklist))
	automations.Use(middleware.RequireRole("ADMIN"))
	automations.Use(middleware.RequireModule("whatsapp", h.queries))
	{
		automations.GET("/triggers", h.ListTriggerOptions)
		automations.PUT("/:trigger", h.UpsertAutomation)
		automations.PATCH("/:trigger/active", h.SetAutomationActive)
		automations.GET("/birthday/preview", h.BirthdayPreview)
	}

	// Consentimento do cliente: quem cadastra clientes registra.
	customers := r.Group("/customers")
	customers.Use(middleware.AuthMiddleware(h.jwtManager, h.blacklist))
	customers.Use(middleware.RequireModule("customers", h.queries))
	{
		customers.PUT("/:id/whatsapp-opt-in", h.SetCustomerOptIn)
	}
}

// validationErrors são os erros de regra que viram 400.
var validationErrors = []error{
	domain.ErrInvalidName, domain.ErrInvalidCategory, domain.ErrInvalidLanguage,
	domain.ErrBodyRequired, domain.ErrBodyTooLong, domain.ErrHeaderTooLong,
	domain.ErrFooterTooLong, domain.ErrFooterVariable, domain.ErrPlaceholderSequence,
	domain.ErrVariablesMismatch, domain.ErrBodyEdgeVariable, domain.ErrHeaderPlaceholder,
	domain.ErrHeaderVariable, domain.ErrUnknownVariable, domain.ErrTriggersRequired,
	domain.ErrUnknownTrigger, domain.ErrVariableNotInTrigger, domain.ErrInvalidSendHour,
	domain.ErrInvalidDaysOffset, domain.ErrCustomTextRequired, domain.ErrCustomTextTooLong,
	domain.ErrTriggerNotSupported, domain.ErrBillingLayout, service.ErrInvalidTrigger,
}

func statusFor(err error) int {
	for _, target := range validationErrors {
		if errors.Is(err, target) {
			return http.StatusBadRequest
		}
	}
	switch {
	case errors.Is(err, service.ErrTemplateNotFound), errors.Is(err, service.ErrAutomationNotFound),
		errors.Is(err, service.ErrCustomerNotFound):
		return http.StatusNotFound
	case errors.Is(err, service.ErrTemplateExists):
		return http.StatusConflict
	case errors.Is(err, service.ErrTemplateNotUsable), errors.Is(err, service.ErrOwnWABANoTemplates),
		errors.Is(err, service.ErrNoMetaTemplateID):
		return http.StatusUnprocessableEntity
	case errors.Is(err, service.ErrMetaNotConfigured):
		return http.StatusServiceUnavailable
	case errors.Is(err, service.ErrMetaRequest):
		return http.StatusBadGateway
	}
	return http.StatusInternalServerError
}

func fail(c *gin.Context, err error) {
	c.JSON(statusFor(err), gin.H{"error": err.Error()})
}

func idParam(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID do template inválido"})
		return uuid.Nil, false
	}
	return id, true
}

func activeQuery(c *gin.Context) (bool, bool) {
	active, err := strconv.ParseBool(c.Query("active"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "informe active=true ou active=false"})
		return false, false
	}
	return active, true
}

// ListPlatformTemplates godoc
// @Summary  Lista o catálogo de templates de WhatsApp da ProTrack
// @Tags     platform
// @Produce  json
// @Success  200 {array} domain.TemplateResponse
// @Router   /platform/whatsapp-templates [get]
func (h *Handler) ListPlatformTemplates(c *gin.Context) {
	res, err := h.service.ListPlatformTemplates(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// ListVariables godoc
// @Summary  Chaves de variável e finalidades disponíveis para os templates
// @Tags     platform
// @Produce  json
// @Router   /platform/whatsapp-templates/variables [get]
func (h *Handler) ListVariables(c *gin.Context) {
	type trigger struct {
		Key   domain.Trigger `json:"key"`
		Label string         `json:"label"`
	}
	triggers := make([]trigger, 0, len(domain.Triggers))
	for _, t := range domain.Triggers {
		triggers = append(triggers, trigger{Key: t, Label: t.Label()})
	}
	c.JSON(http.StatusOK, gin.H{"variables": domain.Variables, "triggers": triggers})
}

// CreatePlatformTemplate godoc
// @Summary      Cria um template no catálogo e envia para aprovação na Meta
// @Description  O template é criado no WABA da ProTrack (META_WABA_ID) e fica pendente até a Meta aprovar.
// @Tags         platform
// @Accept       json
// @Produce      json
// @Param        template body domain.CreatePlatformTemplateRequest true "Template"
// @Success      201 {object} domain.TemplateResponse
// @Failure      400 {object} map[string]string "Template inválido"
// @Failure      409 {object} map[string]string "Nome e idioma já cadastrados"
// @Failure      502 {object} map[string]string "A Meta recusou o template"
// @Router       /platform/whatsapp-templates [post]
func (h *Handler) CreatePlatformTemplate(c *gin.Context) {
	var req domain.CreatePlatformTemplateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	res, err := h.service.CreatePlatformTemplate(c.Request.Context(), req)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, res)
}

// UpdatePlatformTemplate godoc
// @Summary  Edita nome de exibição, descrição e finalidades de um template do catálogo
// @Tags     platform
// @Accept   json
// @Produce  json
// @Param    id path string true "ID do template"
// @Param    template body domain.UpdatePlatformTemplateRequest true "Dados"
// @Success  200 {object} domain.TemplateResponse
// @Router   /platform/whatsapp-templates/{id} [put]
func (h *Handler) UpdatePlatformTemplate(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var req domain.UpdatePlatformTemplateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	res, err := h.service.UpdatePlatformTemplate(c.Request.Context(), id, req)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// SetPlatformTemplateActive godoc
// @Summary  Ativa ou desativa um template do catálogo
// @Tags     platform
// @Produce  json
// @Param    id path string true "ID do template"
// @Param    active query bool true "true ou false"
// @Success  200 {object} domain.TemplateResponse
// @Router   /platform/whatsapp-templates/{id}/active [patch]
func (h *Handler) SetPlatformTemplateActive(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	active, ok := activeQuery(c)
	if !ok {
		return
	}
	res, err := h.service.SetPlatformTemplateActive(c.Request.Context(), id, active)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// SyncPlatformTemplate godoc
// @Summary  Atualiza o status de aprovação do template consultando a Meta
// @Tags     platform
// @Produce  json
// @Param    id path string true "ID do template"
// @Success  200 {object} domain.TemplateResponse
// @Router   /platform/whatsapp-templates/{id}/sync [post]
func (h *Handler) SyncPlatformTemplate(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	res, err := h.service.SyncPlatformTemplate(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func companyAndUser(c *gin.Context) (uuid.UUID, uuid.UUID, bool) {
	companyID, err := extractorcontext.ExtratorCompanyID(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
		return uuid.Nil, uuid.Nil, false
	}
	userID, err := extractorcontext.ExtratorUserID(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
		return uuid.Nil, uuid.Nil, false
	}
	return companyID, userID, true
}

// ListTriggerOptions godoc
// @Summary      Gatilhos de disparo automático com os templates disponíveis
// @Description  Na conta da ProTrack só aparecem templates do catálogo com a finalidade do gatilho; na conta própria, os templates da empresa.
// @Tags         whatsapp-automations
// @Produce      json
// @Security     BearerAuth
// @Success      200 {array} domain.TriggerOption
// @Router       /whatsapp-automations/triggers [get]
func (h *Handler) ListTriggerOptions(c *gin.Context) {
	companyID, _, ok := companyAndUser(c)
	if !ok {
		return
	}
	res, err := h.service.ListTriggerOptions(c.Request.Context(), companyID)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// UpsertAutomation godoc
// @Summary      Cria ou atualiza o disparo automático de um gatilho
// @Tags         whatsapp-automations
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        trigger path string true "birthday"
// @Param        automation body domain.UpsertAutomationRequest true "Automação"
// @Success      200 {object} domain.AutomationResponse
// @Failure      400 {object} map[string]string "Dados inválidos"
// @Failure      422 {object} map[string]string "Template indisponível para o gatilho"
// @Router       /whatsapp-automations/{trigger} [put]
func (h *Handler) UpsertAutomation(c *gin.Context) {
	companyID, userID, ok := companyAndUser(c)
	if !ok {
		return
	}
	var req domain.UpsertAutomationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	res, err := h.service.UpsertAutomation(c.Request.Context(), companyID, userID, c.Param("trigger"), req)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// SetAutomationActive godoc
// @Summary   Liga ou desliga o disparo automático de um gatilho
// @Tags      whatsapp-automations
// @Produce   json
// @Security  BearerAuth
// @Param     trigger path string true "birthday"
// @Param     active query bool true "true ou false"
// @Success   200 {object} domain.AutomationResponse
// @Router    /whatsapp-automations/{trigger}/active [patch]
func (h *Handler) SetAutomationActive(c *gin.Context) {
	companyID, userID, ok := companyAndUser(c)
	if !ok {
		return
	}
	active, ok := activeQuery(c)
	if !ok {
		return
	}
	res, err := h.service.SetAutomationActive(c.Request.Context(), companyID, userID, c.Param("trigger"), active)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// BirthdayPreview godoc
// @Summary   Aniversariantes do mês que receberiam a mensagem e custo estimado
// @Tags      whatsapp-automations
// @Produce   json
// @Security  BearerAuth
// @Param     month query int false "Mês (1-12); padrão: mês atual"
// @Success   200 {object} domain.BirthdayPreview
// @Router    /whatsapp-automations/birthday/preview [get]
func (h *Handler) BirthdayPreview(c *gin.Context) {
	companyID, _, ok := companyAndUser(c)
	if !ok {
		return
	}
	month, _ := strconv.Atoi(c.Query("month"))
	res, err := h.service.BirthdayPreview(c.Request.Context(), companyID, month)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// SetCustomerOptIn godoc
// @Summary      Registra o consentimento do cliente para mensagens de marketing no WhatsApp
// @Description  Sem consentimento o cliente não recebe disparos de marketing (aniversário), pela política da Meta e pela LGPD.
// @Tags         customers
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "ID do cliente"
// @Param        body body domain.OptInRequest true "Consentimento"
// @Success      200 {object} domain.OptInResponse
// @Failure      404 {object} map[string]string "Cliente não encontrado"
// @Router       /customers/{id}/whatsapp-opt-in [put]
func (h *Handler) SetCustomerOptIn(c *gin.Context) {
	companyID, userID, ok := companyAndUser(c)
	if !ok {
		return
	}
	customerID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID do cliente inválido"})
		return
	}
	var req domain.OptInRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	res, err := h.service.SetCustomerOptIn(c.Request.Context(), companyID, userID, customerID, req.OptIn)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}
