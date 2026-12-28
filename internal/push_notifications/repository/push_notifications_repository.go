package repository

import (
	"context"

	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// SaveToken vincula o aparelho ao usuário, tirando-o de quem o usava antes.
func (r *Repository) SaveToken(ctx context.Context, arg db.UpsertPushTokenParams) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if err := q.ReleasePushToken(ctx, db.ReleasePushTokenParams{Token: arg.Token, UserID: arg.UserID}); err != nil {
			return err
		}
		return q.UpsertPushToken(ctx, arg)
	})
}

func (r *Repository) DeleteTokens(ctx context.Context, tokens []string) error {
	return db.New(r.pool).DeletePushTokens(ctx, tokens)
}

func (r *Repository) ListTokensByCompanies(ctx context.Context, companyIDs []pgtype.UUID) ([]db.ListPushTokensByCompaniesRow, error) {
	return db.New(r.pool).ListPushTokensByCompanies(ctx, companyIDs)
}

func (r *Repository) ClaimAnnouncements(ctx context.Context) ([]db.ClaimAnnouncementsToPushRow, error) {
	return db.New(r.pool).ClaimAnnouncementsToPush(ctx)
}

func (r *Repository) ReleaseAnnouncements(ctx context.Context, ids []pgtype.UUID) error {
	return db.New(r.pool).ReleaseAnnouncementsPush(ctx, ids)
}
