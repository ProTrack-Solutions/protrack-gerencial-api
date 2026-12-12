package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	pgconv "github.com/ProTrack-Solutions/protrack-api/internal/adapters/pgtype"
	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	"github.com/ProTrack-Solutions/protrack-api/internal/label/domain"
	"github.com/ProTrack-Solutions/protrack-api/internal/pkg/generator"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type Service struct {
	products  domain.ProductGetter
	companies domain.CompanyGetter
	repo      domain.RepositoryInterface
}

func NewService(products domain.ProductGetter, companies domain.CompanyGetter, repo domain.RepositoryInterface) *Service {
	return &Service{products: products, companies: companies, repo: repo}
}

// GenerateProductsLabelPDF só imprime produtos da empresa do usuário, no modelo
// de etiqueta que ela configurou
func (s *Service) GenerateProductsLabelPDF(ctx context.Context, companyId uuid.UUID, productIDs []domain.GenetareTagProductRequest) (*bytes.Buffer, error) {
	template, _, err := s.loadTemplate(ctx, companyId)
	if err != nil {
		return nil, err
	}
	companyName, err := s.companyName(ctx, companyId, template.Config)
	if err != nil {
		return nil, err
	}

	var products []domain.GenetareTagProduct

	for _, productId := range productIDs {
		product, err := s.products.GetCompanyProductById(ctx, companyId, productId.ProductId)
		if err != nil {
			return nil, err
		}

		copies := int(product.Quantity)
		if productId.Quantity > 0 {
			copies = int(productId.Quantity)
		}
		if len(products)+copies > domain.MaxLabelsPerSheetRequest {
			return nil, domain.ErrTooManyLabels
		}

		label := domain.GenetareTagProduct{
			Name:        product.Name,
			Description: product.Description,
			Amount:      product.SalePrice,
			Barcode:     product.Barcode,
			Color:       product.Color,
			Size:        product.Size,
			CompanyName: companyName,
		}
		if product.ModelName != "" {
			label.Name = product.ModelName
		}

		for i := 0; i < copies; i++ {
			products = append(products, label)
		}
	}

	return generator.GenerateLabelSheetPDF(products, template)
}

// GetTemplate devolve o modelo da empresa, ou o padrão se ela não salvou nenhum
func (s *Service) GetTemplate(ctx context.Context, companyId uuid.UUID) (domain.TemplateResponse, error) {
	template, isDefault, err := s.loadTemplate(ctx, companyId)
	if err != nil {
		return domain.TemplateResponse{}, err
	}
	return domain.TemplateResponse{
		Config:    template.Config,
		Logo:      domain.LogoDataURL(template.Logo),
		IsDefault: isDefault,
	}, nil
}

func (s *Service) SaveTemplate(ctx context.Context, companyId uuid.UUID, req domain.TemplateRequest) error {
	template, err := parseTemplate(req)
	if err != nil {
		return err
	}
	config, err := json.Marshal(template.Config)
	if err != nil {
		return err
	}
	return s.repo.UpsertLabelTemplate(ctx, db.UpsertLabelTemplateParams{
		CompanyID: pgconv.ParseUUIDToPgType(companyId),
		Config:    string(config),
		Logo:      template.Logo,
	})
}

// ResetTemplate apaga o modelo (e o logo) da empresa, que volta ao padrão
func (s *Service) ResetTemplate(ctx context.Context, companyId uuid.UUID) error {
	return s.repo.DeleteLabelTemplate(ctx, pgconv.ParseUUIDToPgType(companyId))
}

// PreviewPDF imprime uma folha de exemplo com um modelo ainda não salvo
func (s *Service) PreviewPDF(ctx context.Context, companyId uuid.UUID, req domain.TemplateRequest) (*bytes.Buffer, error) {
	template, err := parseTemplate(req)
	if err != nil {
		return nil, err
	}
	companyName, err := s.companyName(ctx, companyId, template.Config)
	if err != nil {
		return nil, err
	}

	// Mesmo produto de exemplo do editor no front
	sample := domain.GenetareTagProduct{
		Name:        "Camiseta Básica Algodão",
		Description: "Malha 100% algodão, gola redonda",
		Amount:      89.9,
		Barcode:     "7891234567895",
		Color:       "Azul",
		Size:        "M",
		CompanyName: companyName,
	}
	products := make([]domain.GenetareTagProduct, template.Config.Paper.Columns*template.Config.Paper.Rows)
	for i := range products {
		products[i] = sample
	}
	return generator.GenerateLabelSheetPDF(products, template)
}

func parseTemplate(req domain.TemplateRequest) (domain.Template, error) {
	if err := req.Config.Validate(); err != nil {
		return domain.Template{}, err
	}
	logo, err := domain.ParseLogo(req.Logo)
	if err != nil {
		return domain.Template{}, err
	}
	return domain.Template{Config: req.Config, Logo: logo}, nil
}

func (s *Service) loadTemplate(ctx context.Context, companyId uuid.UUID) (template domain.Template, isDefault bool, err error) {
	row, err := s.repo.GetLabelTemplate(ctx, pgconv.ParseUUIDToPgType(companyId))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Template{Config: domain.DefaultConfig()}, true, nil
	}
	if err != nil {
		return domain.Template{}, false, err
	}
	template.Logo = row.Logo
	if err := json.Unmarshal([]byte(row.Config), &template.Config); err != nil {
		return domain.Template{}, false, err
	}
	return template, false, nil
}

// companyName só consulta a empresa quando o modelo mostra o nome da loja
func (s *Service) companyName(ctx context.Context, companyId uuid.UUID, config domain.Config) (string, error) {
	if !config.Has(domain.ElementCompanyName) {
		return "", nil
	}
	company, err := s.companies.GetCompanyByID(ctx, companyId)
	if err != nil {
		return "", err
	}
	if company.TradeName != "" {
		return company.TradeName, nil
	}
	return company.Name, nil
}
