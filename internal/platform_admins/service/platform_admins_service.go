package service

import (
	"context"
	"errors"
	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/normalize"

	pgconv "github.com/ProTrack-Solutions/protrack-api/internal/adapters/pgtype"
	"github.com/ProTrack-Solutions/protrack-api/internal/auth/adapters/jwt"
	"github.com/ProTrack-Solutions/protrack-api/internal/config"
	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	"github.com/ProTrack-Solutions/protrack-api/internal/platform_admins/domain"
	"github.com/ProTrack-Solutions/protrack-api/internal/platform_admins/repository"
	"github.com/alexedwards/argon2id"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type RepositoryInterface interface {
	GetPlatformAdminByEmail(ctx context.Context, email string) (db.PlatformAdmin, error)
	GetPlatformAdminStatus(ctx context.Context, id pgtype.UUID) (string, error)
}

var ErrInvalidRefreshToken = errors.New("invalid refresh token")

type Service struct {
	repo       RepositoryInterface
	jwtManager *jwt.JWTManager
	cfg        *config.Config
}

func NewService(repo *repository.Repository, cfg *config.Config, jwtManager *jwt.JWTManager) *Service {
	return &Service{
		repo:       repo,
		cfg:        cfg,
		jwtManager: jwtManager,
	}
}

func (s *Service) Login(ctx context.Context, email, password string) (*domain.LoginResponse, error) {
	email = normalize.Email(email)

	admin, err := s.repo.GetPlatformAdminByEmail(ctx, email)
	if err != nil {
		return nil, errors.New("invalid credentials")
	}

	match, err := argon2id.ComparePasswordAndHash(password+s.cfg.SuperAdiminPepper, admin.PasswordHash)
	if err != nil || !match {
		return nil, errors.New("invalid credentials")
	}

	// Admin desativado pelo painel não entra mais
	if status, err := s.repo.GetPlatformAdminStatus(ctx, admin.ID); err != nil || status != "ACTIVE" {
		return nil, errors.New("invalid credentials")
	}

	tokenPair, err := s.jwtManager.GenerateTokenPair(uuid.Nil, pgconv.PgUUIDToUUID(admin.ID), uuid.Nil, "SUPER_ADMIN", jwt.AudiencePlatform, "")
	if err != nil {
		return nil, err
	}

	return &domain.LoginResponse{
		AccessToken:  tokenPair.AccessToken,
		RefreshToken: tokenPair.RefreshToken,
		ExpiresIn:    tokenPair.ExpireIn,
		TokenType:    "Bearer",
	}, nil
}

// Refresh troca o refresh token do painel por um par novo. Só aceita token da
// audience "platform" de um admin que ainda existe e está ativo. O uso único e
// a revogação (logout) são conferidos no handler, junto do Redis.
func (s *Service) Refresh(ctx context.Context, refreshToken string) (*domain.LoginResponse, error) {
	claims, err := s.jwtManager.ValidateToken(refreshToken)
	if err != nil || claims.AudienceValue() != jwt.AudiencePlatform {
		return nil, ErrInvalidRefreshToken
	}
	adminID, err := uuid.Parse(claims.Subject)
	if err != nil {
		return nil, ErrInvalidRefreshToken
	}
	status, err := s.repo.GetPlatformAdminStatus(ctx, pgconv.ParseUUIDToPgType(adminID))
	if err != nil || status != "ACTIVE" {
		return nil, ErrInvalidRefreshToken
	}

	pair, err := s.jwtManager.RefreshToken(refreshToken)
	if err != nil {
		return nil, err
	}
	return &domain.LoginResponse{
		AccessToken:  pair.AccessToken,
		RefreshToken: pair.RefreshToken,
		ExpiresIn:    pair.ExpireIn,
		TokenType:    "Bearer",
	}, nil
}
