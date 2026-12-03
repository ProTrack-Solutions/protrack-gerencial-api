// Package service reúne as operações do painel adm (protrack-adm-web) sobre
// planos, recursos de planos e o admin logado. Reaproveita os serviços de
// planos; aqui ficam só o que eles não cobrem (listar todos, editar um recurso).
package service

import (
	"context"
	"errors"

	pgconv "github.com/ProTrack-Solutions/protrack-api/internal/adapters/pgtype"
	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	planFeaturesDomain "github.com/ProTrack-Solutions/protrack-api/internal/plan_features/domain"
	plansDomain "github.com/ProTrack-Solutions/protrack-api/internal/plans/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	ErrAdminNotFound   = errors.New("admin da plataforma não encontrado")
	ErrPlanNotFound    = errors.New("plano não encontrado")
	ErrFeatureNotFound = errors.New("recurso não encontrado neste plano")
)

type Querier interface {
	PlatformListAllPlans(ctx context.Context) ([]db.Plan, error)
	PlatformGetAdminByID(ctx context.Context, id pgtype.UUID) (db.PlatformGetAdminByIDRow, error)
	PlatformCreatePlanFeature(ctx context.Context, arg db.PlatformCreatePlanFeatureParams) (db.PlanFeature, error)
	PlatformUpdatePlanFeature(ctx context.Context, arg db.PlatformUpdatePlanFeatureParams) (db.PlanFeature, error)
	PlatformDeletePlanFeature(ctx context.Context, arg db.PlatformDeletePlanFeatureParams) (int64, error)
}

type PlansService interface {
	CreatePlans(ctx context.Context, req plansDomain.CreatePlanRequest) error
	GetPlanByID(ctx context.Context, planId uuid.UUID) (plansDomain.PlanResponse, error)
	UpdatePlan(ctx context.Context, planId uuid.UUID, req plansDomain.UpdatePlanParams) error
	TogglePlanActiveStatus(ctx context.Context, planId uuid.UUID, active bool) error
}

type PlanFeaturesService interface {
	ListFeaturesByPlanID(ctx context.Context, planId uuid.UUID) ([]planFeaturesDomain.PlanFeatureResponse, error)
}

type Admin struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Email string    `json:"email"`
}

type Service struct {
	q        Querier
	plans    PlansService
	features PlanFeaturesService
}

func NewService(q Querier, plans PlansService, features PlanFeaturesService) *Service {
	return &Service{q: q, plans: plans, features: features}
}

func (s *Service) Me(ctx context.Context, adminID uuid.UUID) (Admin, error) {
	row, err := s.q.PlatformGetAdminByID(ctx, pgconv.ParseUUIDToPgType(adminID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Admin{}, ErrAdminNotFound
		}
		return Admin{}, err
	}
	return Admin{ID: pgconv.PgUUIDToUUID(row.ID), Name: row.Name, Email: row.Email}, nil
}

// ListPlans devolve todos os planos (ativos, desativados e privados) com os recursos.
func (s *Service) ListPlans(ctx context.Context) ([]plansDomain.PlanResponse, error) {
	rows, err := s.q.PlatformListAllPlans(ctx)
	if err != nil {
		return nil, err
	}

	plans := make([]plansDomain.PlanResponse, 0, len(rows))
	for _, row := range rows {
		plan, err := s.plans.GetPlanByID(ctx, pgconv.PgUUIDToUUID(row.ID))
		if err != nil {
			return nil, err
		}
		plans = append(plans, plan)
	}
	return plans, nil
}

func (s *Service) GetPlan(ctx context.Context, id uuid.UUID) (plansDomain.PlanResponse, error) {
	plan, err := s.plans.GetPlanByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return plansDomain.PlanResponse{}, ErrPlanNotFound
	}
	return plan, err
}

func (s *Service) CreatePlan(ctx context.Context, req plansDomain.CreatePlanRequest) error {
	return s.plans.CreatePlans(ctx, req)
}

func (s *Service) UpdatePlan(ctx context.Context, id uuid.UUID, req plansDomain.UpdatePlanParams) error {
	err := s.plans.UpdatePlan(ctx, id, req)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrPlanNotFound
	}
	return err
}

func (s *Service) TogglePlanActive(ctx context.Context, id uuid.UUID, active bool) error {
	if _, err := s.GetPlan(ctx, id); err != nil {
		return err
	}
	return s.plans.TogglePlanActiveStatus(ctx, id, active)
}

func (s *Service) ListFeatures(ctx context.Context, planID uuid.UUID) ([]planFeaturesDomain.PlanFeatureResponse, error) {
	if _, err := s.GetPlan(ctx, planID); err != nil {
		return nil, err
	}
	features, err := s.features.ListFeaturesByPlanID(ctx, planID)
	if err != nil {
		return nil, err
	}
	if features == nil {
		features = []planFeaturesDomain.PlanFeatureResponse{}
	}
	return features, nil
}

func (s *Service) CreateFeature(ctx context.Context, planID uuid.UUID, req planFeaturesDomain.CreatePlanFeatureRequest) (planFeaturesDomain.PlanFeatureResponse, error) {
	if _, err := s.GetPlan(ctx, planID); err != nil {
		return planFeaturesDomain.PlanFeatureResponse{}, err
	}
	row, err := s.q.PlatformCreatePlanFeature(ctx, db.PlatformCreatePlanFeatureParams{
		PlanID:       pgconv.ParseUUIDToPgType(planID),
		Name:         req.Name,
		IsEnabled:    req.IsEnabled,
		DisplayOrder: req.DisplayOrder,
		FeatureKey:   req.FeatureKey,
		LimitValue:   pgconv.IntToPgInt4(int(req.LimitValue)),
	})
	if err != nil {
		return planFeaturesDomain.PlanFeatureResponse{}, err
	}
	return toFeatureResponse(row), nil
}

func (s *Service) UpdateFeature(ctx context.Context, planID, featureID uuid.UUID, req planFeaturesDomain.CreatePlanFeatureRequest) (planFeaturesDomain.PlanFeatureResponse, error) {
	row, err := s.q.PlatformUpdatePlanFeature(ctx, db.PlatformUpdatePlanFeatureParams{
		ID:           pgconv.ParseUUIDToPgType(featureID),
		PlanID:       pgconv.ParseUUIDToPgType(planID),
		Name:         req.Name,
		IsEnabled:    req.IsEnabled,
		DisplayOrder: req.DisplayOrder,
		FeatureKey:   req.FeatureKey,
		LimitValue:   pgconv.IntToPgInt4(int(req.LimitValue)),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return planFeaturesDomain.PlanFeatureResponse{}, ErrFeatureNotFound
		}
		return planFeaturesDomain.PlanFeatureResponse{}, err
	}
	return toFeatureResponse(row), nil
}

func (s *Service) DeleteFeature(ctx context.Context, planID, featureID uuid.UUID) error {
	n, err := s.q.PlatformDeletePlanFeature(ctx, db.PlatformDeletePlanFeatureParams{
		ID:     pgconv.ParseUUIDToPgType(featureID),
		PlanID: pgconv.ParseUUIDToPgType(planID),
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrFeatureNotFound
	}
	return nil
}

func toFeatureResponse(fe db.PlanFeature) planFeaturesDomain.PlanFeatureResponse {
	return planFeaturesDomain.PlanFeatureResponse{
		ID:           pgconv.PgUUIDToUUID(fe.ID),
		PlanID:       pgconv.PgUUIDToUUID(fe.PlanID),
		Name:         fe.Name,
		IsEnabled:    fe.IsEnabled,
		DisplayOrder: fe.DisplayOrder,
		FeatureKey:   fe.FeatureKey,
		LimitValue:   int64(fe.LimitValue.Int32),
		CreatedAt:    pgconv.PgTimestamptzToTime(fe.CreatedAt),
		UpdatedAt:    pgconv.PgTimestamptzToTime(fe.UpdatedAt),
	}
}
