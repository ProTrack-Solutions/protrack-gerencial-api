package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	pgconv "github.com/ProTrack-Solutions/protrack-api/internal/adapters/pgtype"
	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	"github.com/ProTrack-Solutions/protrack-api/internal/plan_invites/domain"
	plansDomain "github.com/ProTrack-Solutions/protrack-api/internal/plans/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// fakeRepo guarda os convites em memória e reproduz as regras das queries
// (reserva só incrementa convite válido; revogação só uma vez).
type fakeRepo struct {
	invites map[string]*db.PlanInvite
	now     time.Time
}

func newFakeRepo(now time.Time) *fakeRepo {
	return &fakeRepo{invites: map[string]*db.PlanInvite{}, now: now}
}

func (f *fakeRepo) CreatePlanInvite(_ context.Context, arg db.CreatePlanInviteParams) (db.PlanInvite, error) {
	inv := db.PlanInvite{
		ID:        pgconv.ParseUUIDToPgType(uuid.New()),
		Token:     arg.Token,
		PlanID:    arg.PlanID,
		MaxUses:   arg.MaxUses,
		ExpiresAt: arg.ExpiresAt,
		Note:      arg.Note,
		CreatedAt: pgconv.TimeToPgTimestamptz(f.now),
	}
	f.invites[arg.Token] = &inv
	return inv, nil
}

func (f *fakeRepo) GetPlanInviteByToken(_ context.Context, token string) (db.PlanInvite, error) {
	inv, ok := f.invites[token]
	if !ok {
		return db.PlanInvite{}, pgx.ErrNoRows
	}
	return *inv, nil
}

func (f *fakeRepo) ListPlanInvites(_ context.Context, planID pgtype.UUID) ([]db.PlanInvite, error) {
	var res []db.PlanInvite
	for _, inv := range f.invites {
		if !planID.Valid || inv.PlanID == planID {
			res = append(res, *inv)
		}
	}
	return res, nil
}

func (f *fakeRepo) ReservePlanInvite(_ context.Context, token string) (db.PlanInvite, error) {
	inv, ok := f.invites[token]
	if !ok || inv.RevokedAt.Valid || (inv.ExpiresAt.Valid && !inv.ExpiresAt.Time.After(f.now)) || inv.UsedCount >= inv.MaxUses {
		return db.PlanInvite{}, pgx.ErrNoRows
	}
	inv.UsedCount++
	return *inv, nil
}

func (f *fakeRepo) ReleasePlanInvite(_ context.Context, id pgtype.UUID) error {
	for _, inv := range f.invites {
		if inv.ID == id && inv.UsedCount > 0 {
			inv.UsedCount--
		}
	}
	return nil
}

func (f *fakeRepo) RevokePlanInvite(_ context.Context, id pgtype.UUID) (int64, error) {
	for _, inv := range f.invites {
		if inv.ID == id && !inv.RevokedAt.Valid {
			inv.RevokedAt = pgconv.TimeToPgTimestamptz(f.now)
			return 1, nil
		}
	}
	return 0, nil
}

type fakePlans map[uuid.UUID]plansDomain.PlanResponse

func (f fakePlans) GetPlanByID(_ context.Context, id uuid.UUID) (plansDomain.PlanResponse, error) {
	p, ok := f[id]
	if !ok {
		return plansDomain.PlanResponse{}, pgx.ErrNoRows
	}
	return p, nil
}

func setup(t *testing.T) (*Service, *fakeRepo, fakePlans, uuid.UUID) {
	t.Helper()
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	planID := uuid.New()
	plans := fakePlans{planID: {ID: planID, Name: "Plano Cliente X", Active: true, IsPrivate: true}}
	repo := newFakeRepo(now)
	svc := NewService(repo, plans, "https://app.example.com")
	svc.now = func() time.Time { return now }
	return svc, repo, plans, planID
}

func TestCreate_DefaultsToOneUseAndBuildsURL(t *testing.T) {
	svc, _, _, planID := setup(t)

	res, err := svc.Create(context.Background(), domain.CreatePlanInviteRequest{PlanID: planID, Note: "Cliente X"})
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if res.MaxUses != 1 || res.RemainingUses != 1 || res.Status != domain.StatusActive {
		t.Fatalf("convite inesperado: %+v", res)
	}
	if len(res.Token) != 32 {
		t.Fatalf("token com tamanho %d, esperado 32", len(res.Token))
	}
	if res.URL != "https://app.example.com/register?invite="+res.Token {
		t.Fatalf("url inesperada: %s", res.URL)
	}
	if res.Note == nil || *res.Note != "Cliente X" {
		t.Fatalf("note inesperada: %v", res.Note)
	}
}

func TestCreate_PlanErrors(t *testing.T) {
	svc, _, plans, planID := setup(t)

	if _, err := svc.Create(context.Background(), domain.CreatePlanInviteRequest{PlanID: uuid.New()}); !errors.Is(err, ErrPlanNotFound) {
		t.Fatalf("plano inexistente: erro = %v", err)
	}

	p := plans[planID]
	p.Active = false
	plans[planID] = p
	if _, err := svc.Create(context.Background(), domain.CreatePlanInviteRequest{PlanID: planID}); !errors.Is(err, ErrPlanInactive) {
		t.Fatalf("plano desativado: erro = %v", err)
	}
}

func TestReserve_RespectsMaxUses(t *testing.T) {
	svc, _, _, planID := setup(t)
	ctx := context.Background()

	inv, err := svc.Create(ctx, domain.CreatePlanInviteRequest{PlanID: planID, MaxUses: 1})
	if err != nil {
		t.Fatal(err)
	}

	r, err := svc.Reserve(ctx, inv.Token)
	if err != nil {
		t.Fatalf("primeiro uso: %v", err)
	}
	if r.PlanID != planID || r.InviteID != inv.ID {
		t.Fatalf("reserva inesperada: %+v", r)
	}

	if _, err := svc.Reserve(ctx, inv.Token); !errors.Is(err, ErrInviteUnavailable) {
		t.Fatalf("segundo uso: erro = %v, esperado ErrInviteUnavailable", err)
	}
}

func TestRelease_ReturnsTheUse(t *testing.T) {
	svc, _, _, planID := setup(t)
	ctx := context.Background()

	inv, _ := svc.Create(ctx, domain.CreatePlanInviteRequest{PlanID: planID})
	r, err := svc.Reserve(ctx, inv.Token)
	if err != nil {
		t.Fatal(err)
	}

	if err := svc.Release(ctx, r.InviteID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Reserve(ctx, inv.Token); err != nil {
		t.Fatalf("depois de devolver o uso o link deveria funcionar: %v", err)
	}
}

func TestReserve_UnknownAndRevoked(t *testing.T) {
	svc, _, _, planID := setup(t)
	ctx := context.Background()

	if _, err := svc.Reserve(ctx, "nao-existe"); !errors.Is(err, ErrInviteNotFound) {
		t.Fatalf("token inexistente: erro = %v", err)
	}
	if _, err := svc.Reserve(ctx, ""); !errors.Is(err, ErrInviteNotFound) {
		t.Fatalf("token vazio: erro = %v", err)
	}

	inv, _ := svc.Create(ctx, domain.CreatePlanInviteRequest{PlanID: planID, MaxUses: 5})
	if err := svc.Revoke(ctx, inv.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Reserve(ctx, inv.Token); !errors.Is(err, ErrInviteUnavailable) {
		t.Fatalf("convite revogado: erro = %v", err)
	}
	if err := svc.Revoke(ctx, inv.ID); !errors.Is(err, ErrInviteNotFound) {
		t.Fatalf("revogar de novo: erro = %v", err)
	}
}

func TestGetPublic(t *testing.T) {
	svc, repo, _, planID := setup(t)
	ctx := context.Background()

	inv, _ := svc.Create(ctx, domain.CreatePlanInviteRequest{PlanID: planID, MaxUses: 2})

	res, err := svc.GetPublic(ctx, inv.Token)
	if err != nil {
		t.Fatal(err)
	}
	if res.Plan.ID != planID || res.RemainingUses != 2 {
		t.Fatalf("resposta inesperada: %+v", res)
	}

	// Expira o convite
	repo.invites[inv.Token].ExpiresAt = pgconv.TimeToPgTimestamptz(repo.now.Add(-time.Minute))
	if _, err := svc.GetPublic(ctx, inv.Token); !errors.Is(err, ErrInviteUnavailable) {
		t.Fatalf("convite expirado: erro = %v", err)
	}

	if _, err := svc.GetPublic(ctx, "nao-existe"); !errors.Is(err, ErrInviteNotFound) {
		t.Fatalf("token inexistente: erro = %v", err)
	}
}

func TestGenerateToken_IsURLSafeAndUnique(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		tok, err := generateToken()
		if err != nil {
			t.Fatal(err)
		}
		if strings.ContainsAny(tok, "+/=") {
			t.Fatalf("token não é URL-safe: %s", tok)
		}
		if seen[tok] {
			t.Fatalf("token repetido: %s", tok)
		}
		seen[tok] = true
	}
}
