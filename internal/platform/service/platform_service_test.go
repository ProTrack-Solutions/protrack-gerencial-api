package service

import (
	"context"
	"errors"
	"testing"

	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	planFeaturesDomain "github.com/ProTrack-Solutions/protrack-api/internal/plan_features/domain"
	plansDomain "github.com/ProTrack-Solutions/protrack-api/internal/plans/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type fakeQ struct {
	plans       []db.Plan
	updateErr   error
	deletedRows int64
	created     *db.PlatformCreatePlanFeatureParams
}

func (f *fakeQ) PlatformListAllPlans(context.Context) ([]db.Plan, error) { return f.plans, nil }
func (f *fakeQ) PlatformGetAdminByID(context.Context, pgtype.UUID) (db.PlatformGetAdminByIDRow, error) {
	return db.PlatformGetAdminByIDRow{}, pgx.ErrNoRows
}
func (f *fakeQ) PlatformCreatePlanFeature(_ context.Context, arg db.PlatformCreatePlanFeatureParams) (db.PlanFeature, error) {
	f.created = &arg
	return db.PlanFeature{PlanID: arg.PlanID, Name: arg.Name, FeatureKey: arg.FeatureKey, LimitValue: arg.LimitValue}, nil
}
func (f *fakeQ) PlatformUpdatePlanFeature(context.Context, db.PlatformUpdatePlanFeatureParams) (db.PlanFeature, error) {
	return db.PlanFeature{}, f.updateErr
}
func (f *fakeQ) PlatformDeletePlanFeature(context.Context, db.PlatformDeletePlanFeatureParams) (int64, error) {
	return f.deletedRows, nil
}

type fakePlans map[uuid.UUID]plansDomain.PlanResponse

func (f fakePlans) CreatePlans(context.Context, plansDomain.CreatePlanRequest) error { return nil }
func (f fakePlans) GetPlanByID(_ context.Context, id uuid.UUID) (plansDomain.PlanResponse, error) {
	p, ok := f[id]
	if !ok {
		return p, pgx.ErrNoRows
	}
	return p, nil
}
func (f fakePlans) UpdatePlan(ctx context.Context, id uuid.UUID, _ plansDomain.UpdatePlanParams) error {
	_, err := f.GetPlanByID(ctx, id)
	return err
}
func (f fakePlans) TogglePlanActiveStatus(context.Context, uuid.UUID, bool) error { return nil }

type fakeFeatures struct{}

func (fakeFeatures) ListFeaturesByPlanID(context.Context, uuid.UUID) ([]planFeaturesDomain.PlanFeatureResponse, error) {
	return nil, nil
}

func TestPlatformService(t *testing.T) {
	ctx := context.Background()
	planID := uuid.New()
	privateID := uuid.New()
	plans := fakePlans{
		planID:    {ID: planID, Name: "Pro", Active: true},
		privateID: {ID: privateID, Name: "Cliente X", Active: true, IsPrivate: true},
	}
	q := &fakeQ{plans: []db.Plan{
		{ID: pgtype.UUID{Bytes: planID, Valid: true}},
		{ID: pgtype.UUID{Bytes: privateID, Valid: true}},
	}}
	svc := NewService(q, plans, fakeFeatures{})

	t.Run("lista inclui planos privados", func(t *testing.T) {
		got, err := svc.ListPlans(ctx)
		if err != nil || len(got) != 2 || !got[1].IsPrivate {
			t.Fatalf("ListPlans = %+v, %v", got, err)
		}
	})

	t.Run("me sem admin", func(t *testing.T) {
		if _, err := svc.Me(ctx, uuid.New()); !errors.Is(err, ErrAdminNotFound) {
			t.Fatalf("erro = %v", err)
		}
	})

	t.Run("plano inexistente vira 404", func(t *testing.T) {
		if _, err := svc.GetPlan(ctx, uuid.New()); !errors.Is(err, ErrPlanNotFound) {
			t.Fatalf("GetPlan: %v", err)
		}
		if err := svc.UpdatePlan(ctx, uuid.New(), plansDomain.UpdatePlanParams{}); !errors.Is(err, ErrPlanNotFound) {
			t.Fatalf("UpdatePlan: %v", err)
		}
		if err := svc.TogglePlanActive(ctx, uuid.New(), false); !errors.Is(err, ErrPlanNotFound) {
			t.Fatalf("TogglePlanActive: %v", err)
		}
		if _, err := svc.CreateFeature(ctx, uuid.New(), planFeaturesDomain.CreatePlanFeatureRequest{}); !errors.Is(err, ErrPlanNotFound) {
			t.Fatalf("CreateFeature: %v", err)
		}
	})

	t.Run("features vazias viram lista vazia", func(t *testing.T) {
		got, err := svc.ListFeatures(ctx, planID)
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("ListFeatures = %v, %v", got, err)
		}
	})

	t.Run("cria recurso no plano", func(t *testing.T) {
		f, err := svc.CreateFeature(ctx, planID, planFeaturesDomain.CreatePlanFeatureRequest{Name: "Usuários", FeatureKey: "max_users", LimitValue: 5})
		if err != nil || f.LimitValue != 5 || f.PlanID != planID {
			t.Fatalf("CreateFeature = %+v, %v", f, err)
		}
	})

	t.Run("recurso de outro plano vira 404", func(t *testing.T) {
		q.updateErr = pgx.ErrNoRows
		if _, err := svc.UpdateFeature(ctx, planID, uuid.New(), planFeaturesDomain.CreatePlanFeatureRequest{}); !errors.Is(err, ErrFeatureNotFound) {
			t.Fatalf("UpdateFeature: %v", err)
		}
		q.deletedRows = 0
		if err := svc.DeleteFeature(ctx, planID, uuid.New()); !errors.Is(err, ErrFeatureNotFound) {
			t.Fatalf("DeleteFeature: %v", err)
		}
	})
}
