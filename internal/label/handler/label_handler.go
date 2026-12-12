package handler

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/cache"
	"github.com/ProTrack-Solutions/protrack-api/internal/auth/adapters/jwt"
	departmentModulesDomain "github.com/ProTrack-Solutions/protrack-api/internal/department_modules/domain"
	"github.com/ProTrack-Solutions/protrack-api/internal/label/domain"
	"github.com/ProTrack-Solutions/protrack-api/internal/label/service"
	extractorcontext "github.com/ProTrack-Solutions/protrack-api/internal/pkg/extractorContext"
	productsDomain "github.com/ProTrack-Solutions/protrack-api/internal/products/domain"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
)

// maxTemplateBytes comporta o logo de 1 MB em base64 mais o layout
const maxTemplateBytes = 2 << 20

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

// DownloadLabels godoc
// @Summary      Gera PDF de etiquetas de produtos
// @Tags         label
// @Accept       application/json
// @Produce      application/pdf
// @Security     BearerAuth
// @Param        request body []domain.GenetareTagProductRequest true "Lista de produtos para gerar etiquetas"
// @Success      200 {file} file
// @Failure      400 {object} gin.H
// @Failure      500 {object} gin.H
// @Router       /label/download [post]
func (h *Handler) DownloadLabels(c *gin.Context) {
	var req []domain.GenetareTagProductRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	companyAny, exists := c.Get("company_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "company_id null"})
		return
	}

	pdfBuffer, err := h.service.GenerateProductsLabelPDF(c.Request.Context(), companyAny.(uuid.UUID), req)
	if errors.Is(err, domain.ErrTooManyLabels) {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if errors.Is(err, productsDomain.ErrProductNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "produto não encontrado"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Erro ao gerar PDF de etiquetas",
		})
		return
	}

	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Disposition", "attachment; filename=\"etiquetas_produtos.pdf\"")
	c.Header("Content-Length", fmt.Sprintf("%d", pdfBuffer.Len()))

	c.Data(http.StatusOK, "application/pdf", pdfBuffer.Bytes())
}

// GetTemplate godoc
// @Summary      Modelo de etiqueta da empresa
// @Description  Sem modelo salvo, devolve o padrão com is_default = true
// @Tags         label
// @Produce      json
// @Security     BearerAuth
// @Success      200 {object} domain.TemplateResponse
// @Failure      500 {object} map[string]string
// @Router       /label/template [get]
func (h *Handler) GetTemplate(c *gin.Context) {
	companyId, err := extractorcontext.ExtratorCompanyID(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
		return
	}
	template, err := h.service.GetTemplate(c.Request.Context(), companyId)
	if err != nil {
		respondTemplateError(c, err, "erro ao carregar o modelo de etiqueta")
		return
	}
	c.JSON(http.StatusOK, template)
}

// SaveTemplate godoc
// @Summary      Salva o modelo de etiqueta da empresa
// @Tags         label
// @Accept       json
// @Security     BearerAuth
// @Param        template body domain.TemplateRequest true "Modelo"
// @Success      204
// @Failure      400 {object} map[string]string
// @Failure      500 {object} map[string]string
// @Router       /label/template [put]
func (h *Handler) SaveTemplate(c *gin.Context) {
	companyId, req, ok := bindTemplate(c)
	if !ok {
		return
	}
	if err := h.service.SaveTemplate(c.Request.Context(), companyId, req); err != nil {
		respondTemplateError(c, err, "erro ao salvar o modelo de etiqueta")
		return
	}
	c.Status(http.StatusNoContent)
}

// ResetTemplate godoc
// @Summary      Volta a empresa ao modelo de etiqueta padrão
// @Tags         label
// @Security     BearerAuth
// @Success      204
// @Failure      500 {object} map[string]string
// @Router       /label/template [delete]
func (h *Handler) ResetTemplate(c *gin.Context) {
	companyId, err := extractorcontext.ExtratorCompanyID(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
		return
	}
	if err := h.service.ResetTemplate(c.Request.Context(), companyId); err != nil {
		respondTemplateError(c, err, "erro ao restaurar o modelo de etiqueta")
		return
	}
	c.Status(http.StatusNoContent)
}

// PreviewTemplate godoc
// @Summary      Folha de teste com um modelo ainda não salvo
// @Tags         label
// @Accept       json
// @Produce      application/pdf
// @Security     BearerAuth
// @Param        template body domain.TemplateRequest true "Modelo"
// @Success      200 {file} file
// @Failure      400 {object} map[string]string
// @Failure      500 {object} map[string]string
// @Router       /label/preview [post]
func (h *Handler) PreviewTemplate(c *gin.Context) {
	companyId, req, ok := bindTemplate(c)
	if !ok {
		return
	}
	pdf, err := h.service.PreviewPDF(c.Request.Context(), companyId, req)
	if err != nil {
		respondTemplateError(c, err, "erro ao gerar a folha de teste")
		return
	}
	c.Data(http.StatusOK, "application/pdf", pdf.Bytes())
}

func bindTemplate(c *gin.Context) (uuid.UUID, domain.TemplateRequest, bool) {
	var req domain.TemplateRequest
	companyId, err := extractorcontext.ExtratorCompanyID(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
		return uuid.Nil, req, false
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxTemplateBytes)
	if err := c.ShouldBindJSON(&req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "o logo deve ter no máximo 1 MB"})
		} else {
			c.JSON(http.StatusBadRequest, gin.H{"error": "modelo de etiqueta inválido"})
		}
		return uuid.Nil, req, false
	}
	return companyId, req, true
}

func respondTemplateError(c *gin.Context, err error, message string) {
	var invalid *domain.ValidationError
	if errors.As(err, &invalid) {
		c.JSON(http.StatusBadRequest, gin.H{"error": invalid.Message})
		return
	}
	log.Error().Err(err).Msg(message)
	c.JSON(http.StatusInternalServerError, gin.H{"error": message})
}
