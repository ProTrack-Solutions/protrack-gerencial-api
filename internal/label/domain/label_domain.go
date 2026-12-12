package domain

import (
	"context"
	"errors"

	companiesDomain "github.com/ProTrack-Solutions/protrack-api/internal/companies/domain"
	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	productsDomain "github.com/ProTrack-Solutions/protrack-api/internal/products/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type GenetareTagProduct struct {
	// Modelo da grade, ou o nome do produto quando ele não tem grade
	Name        string
	Description string
	Amount      float64
	Barcode     string
	Color       string
	Size        string
	CompanyName string
}

type GenetareTagProductRequest struct {
	ProductId uuid.UUID `json:"product_id"`
	// Quantidade de etiquetas; 0 ou omitido imprime uma por peça em estoque
	Quantity int32 `json:"quantity"`
}

// MaxLabelsPerSheetRequest evita PDFs gigantes por engano
const MaxLabelsPerSheetRequest = 5000

var ErrTooManyLabels = errors.New("no máximo 5000 etiquetas por vez")

type RepositoryInterface interface {
	GetLabelTemplate(ctx context.Context, companyId pgtype.UUID) (db.LabelTemplate, error)
	UpsertLabelTemplate(ctx context.Context, arg db.UpsertLabelTemplateParams) error
	DeleteLabelTemplate(ctx context.Context, companyId pgtype.UUID) error
}

type ProductGetter interface {
	GetCompanyProductById(ctx context.Context, companyId, id uuid.UUID) (productsDomain.ProductResponse, error)
}

type CompanyGetter interface {
	GetCompanyByID(ctx context.Context, id uuid.UUID) (companiesDomain.CompanyResponse, error)
}
