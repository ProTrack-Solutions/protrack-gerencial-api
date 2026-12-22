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

func (r *Repository) CreateGoal(ctx context.Context, arg db.CreateGoalParams) (pgtype.UUID, error) {
	return r.queries().CreateGoal(ctx, arg)
}

func (r *Repository) UpdateGoal(ctx context.Context, arg db.UpdateGoalParams) (int64, error) {
	return r.queries().UpdateGoal(ctx, arg)
}

func (r *Repository) DeleteGoal(ctx context.Context, arg db.DeleteGoalParams) (int64, error) {
	return r.queries().DeleteGoal(ctx, arg)
}

func (r *Repository) GetGoal(ctx context.Context, arg db.GetGoalParams) (db.GetGoalRow, error) {
	return r.queries().GetGoal(ctx, arg)
}

func (r *Repository) ListGoals(ctx context.Context, arg db.ListGoalsParams) ([]db.ListGoalsRow, error) {
	return r.queries().ListGoals(ctx, arg)
}

func (r *Repository) GetGoalCompanyUser(ctx context.Context, arg db.GetGoalCompanyUserParams) (db.GetGoalCompanyUserRow, error) {
	return r.queries().GetGoalCompanyUser(ctx, arg)
}

func (r *Repository) ListGoalCompanyUsers(ctx context.Context, companyID pgtype.UUID) ([]db.ListGoalCompanyUsersRow, error) {
	return r.queries().ListGoalCompanyUsers(ctx, companyID)
}

func (r *Repository) GetGoalCompanyTimezone(ctx context.Context, companyID pgtype.UUID) (string, error) {
	return r.queries().GetGoalCompanyTimezone(ctx, companyID)
}

func (r *Repository) GetGoalSalesTotalsByUser(ctx context.Context, arg db.GetGoalSalesTotalsByUserParams) ([]db.GetGoalSalesTotalsByUserRow, error) {
	return r.queries().GetGoalSalesTotalsByUser(ctx, arg)
}
