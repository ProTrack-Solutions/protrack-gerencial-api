package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	pgconv "github.com/ProTrack-Solutions/protrack-api/internal/adapters/pgtype"
	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	"github.com/ProTrack-Solutions/protrack-api/internal/plan_invites/domain"
	plansDomain "github.com/ProTrack-Solutions/protrack-api/internal/plans/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	ErrInviteNotFound = errors.New("link de assinatura não encontrado")
	// ErrInviteUnavailable cobre convites revogados, expirados ou sem usos restantes.
	ErrInviteUnavailable = errors.New("este link de assinatura expirou ou já foi utilizado")
	ErrPlanNotFound      = errors.New("plano não encontrado")
	ErrPlanInactive      = errors.New("o plano está desativado")
)

type RepositoryInterface interface {
	CreatePlanInvite(ctx context.Context, arg db.CreatePlanInviteParams) (db.PlanInvite, error)
	GetPlanInviteByToken(ctx context.Context, token string) (db.PlanInvite, error)
	ListPlanInvites(ctx context.Context, planID pgtype.UUID) ([]db.PlanInvite, error)
	ReservePlanInvite(ctx context.Context, token string) (db.PlanInvite, error)
	ReleasePlanInvite(ctx context.Context, id pgtype.UUID) error
	RevokePlanInvite(ctx context.Context, id pgtype.UUID) (int64, error)
}

type PlansServiceInterface interface {
	GetPlanByID(ctx context.Context, planId uuid.UUID) (plansDomain.PlanResponse, error)
}

type Service struct {
	repo        RepositoryInterface
	plans       PlansServiceInterface
	frontendURL string
	now         func() time.Time
}

func NewService(repo RepositoryInterface, plans PlansServiceInterface, frontendURL string) *Service {
	return &Service{repo: repo, plans: plans, frontendURL: frontendURL, now: time.Now}
}

func (s *Service) Create(ctx context.Context, req domain.CreatePlanInviteRequest) (domain.PlanInviteResponse, error) {
	if err := req.Normalize(s.now()); err != nil {
		return domain.PlanInviteResponse{}, err
	}

	plan, err := s.plans.GetPlanByID(ctx, req.PlanID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.PlanInviteResponse{}, ErrPlanNotFound
		}
		return domain.PlanInviteResponse{}, err
	}
	if !plan.Active {
		return domain.PlanInviteResponse{}, ErrPlanInactive
	}

	token, err := generateToken()
	if err != nil {
		return domain.PlanInviteResponse{}, fmt.Errorf("gerando token do convite: %w", err)
	}

	var expiresAt pgtype.Timestamptz
	if req.ExpiresAt != nil {
		expiresAt = pgconv.TimeToPgTimestamptz(*req.ExpiresAt)
	}

	invite, err := s.repo.CreatePlanInvite(ctx, db.CreatePlanInviteParams{
		Token:     token,
		PlanID:    pgconv.ParseUUIDToPgType(req.PlanID),
		MaxUses:   req.MaxUses,
		ExpiresAt: expiresAt,
		Note:      pgconv.ParseStringToPgType(req.Note),
	})
	if err != nil {
		return domain.PlanInviteResponse{}, err
	}

	return s.toResponse(invite), nil
}

// List lista os convites; planID opcional filtra por plano.
func (s *Service) List(ctx context.Context, planID *uuid.UUID) ([]domain.PlanInviteResponse, error) {
	invites, err := s.repo.ListPlanInvites(ctx, pgconv.OptionalPtrUUIDToPgType(planID))
	if err != nil {
		return nil, err
	}

	res := make([]domain.PlanInviteResponse, 0, len(invites))
	for _, invite := range invites {
		res = append(res, s.toResponse(invite))
	}
	return res, nil
}

func (s *Service) Revoke(ctx context.Context, id uuid.UUID) error {
	rows, err := s.repo.RevokePlanInvite(ctx, pgconv.ParseUUIDToPgType(id))
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrInviteNotFound
	}
	return nil
}

// GetPublic devolve o plano de um convite válido, para a tela de cadastro.
func (s *Service) GetPublic(ctx context.Context, token string) (domain.PublicPlanInviteResponse, error) {
	invite, err := s.repo.GetPlanInviteByToken(ctx, token)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.PublicPlanInviteResponse{}, ErrInviteNotFound
		}
		return domain.PublicPlanInviteResponse{}, err
	}

	res := s.toResponse(invite)
	if res.Status != domain.StatusActive {
		return domain.PublicPlanInviteResponse{}, ErrInviteUnavailable
	}

	plan, err := s.plans.GetPlanByID(ctx, res.PlanID)
	if err != nil {
		return domain.PublicPlanInviteResponse{}, err
	}
	if !plan.Active {
		return domain.PublicPlanInviteResponse{}, ErrInviteUnavailable
	}

	return domain.PublicPlanInviteResponse{
		Plan:          plan,
		RemainingUses: res.RemainingUses,
		ExpiresAt:     res.ExpiresAt,
	}, nil
}

// Reserve consome um uso do convite de forma atômica. Se o cadastro falhar
// depois disso, o chamador deve devolver o uso com Release.
func (s *Service) Reserve(ctx context.Context, token string) (domain.Reservation, error) {
	if token == "" {
		return domain.Reservation{}, ErrInviteNotFound
	}

	invite, err := s.repo.ReservePlanInvite(ctx, token)
	if err == nil {
		return domain.Reservation{
			InviteID: pgconv.PgUUIDToUUID(invite.ID),
			PlanID:   pgconv.PgUUIDToUUID(invite.PlanID),
		}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return domain.Reservation{}, err
	}

	// Nenhuma linha atualizada: o token não existe ou o convite não vale mais.
	if _, err := s.repo.GetPlanInviteByToken(ctx, token); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Reservation{}, ErrInviteNotFound
		}
		return domain.Reservation{}, err
	}
	return domain.Reservation{}, ErrInviteUnavailable
}

func (s *Service) Release(ctx context.Context, inviteID uuid.UUID) error {
	return s.repo.ReleasePlanInvite(ctx, pgconv.ParseUUIDToPgType(inviteID))
}

func (s *Service) inviteURL(token string) string {
	return fmt.Sprintf("%s/register?invite=%s", s.frontendURL, token)
}

func (s *Service) toResponse(invite db.PlanInvite) domain.PlanInviteResponse {
	expiresAt := pgconv.PgTimestamptzToTimePtr(invite.ExpiresAt)
	revokedAt := pgconv.PgTimestamptzToTimePtr(invite.RevokedAt)

	remaining := invite.MaxUses - invite.UsedCount
	if remaining < 0 {
		remaining = 0
	}

	return domain.PlanInviteResponse{
		ID:            pgconv.PgUUIDToUUID(invite.ID),
		Token:         invite.Token,
		URL:           s.inviteURL(invite.Token),
		PlanID:        pgconv.PgUUIDToUUID(invite.PlanID),
		MaxUses:       invite.MaxUses,
		UsedCount:     invite.UsedCount,
		RemainingUses: remaining,
		Status:        domain.Status(revokedAt, expiresAt, invite.UsedCount, invite.MaxUses, s.now()),
		ExpiresAt:     expiresAt,
		RevokedAt:     revokedAt,
		Note:          pgconv.ParsePgTextToStringPtr(invite.Note),
		CreatedAt:     pgconv.PgTimestamptzToTime(invite.CreatedAt),
	}
}

// generateToken gera 24 bytes aleatórios (192 bits) em base64 URL-safe: 32 caracteres.
func generateToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
