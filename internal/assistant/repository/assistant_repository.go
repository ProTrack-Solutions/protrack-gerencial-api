package repository

import (
	"context"

	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
)

// Repository consultas da Bia e o registro de uso (assistant_interactions)
type Repository struct {
	db db.DBTX
}

func NewRepository(db db.DBTX) *Repository {
	return &Repository{db: db}
}

func (r *Repository) queries() *db.Queries {
	return db.New(r.db)
}

func (r *Repository) AssistantSearchProducts(ctx context.Context, arg db.AssistantSearchProductsParams) ([]db.AssistantSearchProductsRow, error) {
	return r.queries().AssistantSearchProducts(ctx, arg)
}

func (r *Repository) InsertAssistantInteraction(ctx context.Context, arg db.InsertAssistantInteractionParams) (pgtype.UUID, error) {
	return r.queries().InsertAssistantInteraction(ctx, arg)
}

func (r *Repository) SetAssistantFeedback(ctx context.Context, arg db.SetAssistantFeedbackParams) (int64, error) {
	return r.queries().SetAssistantFeedback(ctx, arg)
}
