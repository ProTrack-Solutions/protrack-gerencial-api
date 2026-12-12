package repository

import (
	"context"

	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
)

type Repository struct {
	db db.DBTX
}

func NewRepository(db db.DBTX) *Repository {
	return &Repository{db: db}
}

func (r *Repository) GetLabelTemplate(ctx context.Context, companyId pgtype.UUID) (db.LabelTemplate, error) {
	return db.New(r.db).GetLabelTemplate(ctx, companyId)
}

func (r *Repository) UpsertLabelTemplate(ctx context.Context, arg db.UpsertLabelTemplateParams) error {
	return db.New(r.db).UpsertLabelTemplate(ctx, arg)
}

func (r *Repository) DeleteLabelTemplate(ctx context.Context, companyId pgtype.UUID) error {
	return db.New(r.db).DeleteLabelTemplate(ctx, companyId)
}
