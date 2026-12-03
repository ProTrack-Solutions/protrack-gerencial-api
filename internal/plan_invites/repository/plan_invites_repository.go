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

func (r *Repository) queries() *db.Queries {
	return db.New(r.db)
}

func (r *Repository) CreatePlanInvite(ctx context.Context, arg db.CreatePlanInviteParams) (db.PlanInvite, error) {
	return r.queries().CreatePlanInvite(ctx, arg)
}

func (r *Repository) GetPlanInviteByToken(ctx context.Context, token string) (db.PlanInvite, error) {
	return r.queries().GetPlanInviteByToken(ctx, token)
}

func (r *Repository) ListPlanInvites(ctx context.Context, planID pgtype.UUID) ([]db.PlanInvite, error) {
	return r.queries().ListPlanInvites(ctx, planID)
}

func (r *Repository) ReservePlanInvite(ctx context.Context, token string) (db.PlanInvite, error) {
	return r.queries().ReservePlanInvite(ctx, token)
}

func (r *Repository) ReleasePlanInvite(ctx context.Context, id pgtype.UUID) error {
	return r.queries().ReleasePlanInvite(ctx, id)
}

func (r *Repository) RevokePlanInvite(ctx context.Context, id pgtype.UUID) (int64, error) {
	return r.queries().RevokePlanInvite(ctx, id)
}
