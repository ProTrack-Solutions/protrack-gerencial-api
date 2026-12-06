package repository

import (
	"context"

	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct {
	pool *pgxpool.Pool
	q    *db.Queries
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{
		pool: pool,
		q:    db.New(pool),
	}
}

func (r *Repository) GetPlatformAdminByEmail(ctx context.Context, email string) (db.PlatformAdmin, error) {
	return r.q.GetPlatformAdminByEmail(ctx, email)
}

// GetPlatformAdminStatus devolve ACTIVE/INACTIVE (pgx.ErrNoRows se o admin não existir).
func (r *Repository) GetPlatformAdminStatus(ctx context.Context, id pgtype.UUID) (string, error) {
	return r.q.PlatformGetAdminStatus(ctx, id)
}
