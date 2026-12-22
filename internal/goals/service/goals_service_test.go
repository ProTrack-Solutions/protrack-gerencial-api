package service

import (
	"context"
	"errors"
	"testing"
	"time"

	pgconv "github.com/ProTrack-Solutions/protrack-api/internal/adapters/pgtype"
	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	"github.com/ProTrack-Solutions/protrack-api/internal/goals/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

type fakeGoal struct {
	companyID uuid.UUID
	row       db.ListGoalsRow
}

// fakeRepo guarda as metas em memória e reproduz as regras das queries
// (escopo por empresa, unique por tipo/usuário/mês, filtros da listagem).
type fakeRepo struct {
	tz        string
	goals     map[uuid.UUID]*fakeGoal
	users     map[uuid.UUID]db.ListGoalCompanyUsersRow
	userCo    map[uuid.UUID]uuid.UUID
	totals    map[time.Time][]db.GetGoalSalesTotalsByUserRow // por início do período
	lastTotal db.GetGoalSalesTotalsByUserParams
	calls     int
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		tz:     "America/Sao_Paulo",
		goals:  map[uuid.UUID]*fakeGoal{},
		users:  map[uuid.UUID]db.ListGoalCompanyUsersRow{},
		userCo: map[uuid.UUID]uuid.UUID{},
		totals: map[time.Time][]db.GetGoalSalesTotalsByUserRow{},
	}
}

func (f *fakeRepo) addUser(companyID uuid.UUID, name string) uuid.UUID {
	id := uuid.New()
	f.users[id] = db.ListGoalCompanyUsersRow{ID: pgconv.ParseUUIDToPgType(id), Name: name, Role: "USER"}
	f.userCo[id] = companyID
	return id
}

func (f *fakeRepo) CreateGoal(_ context.Context, arg db.CreateGoalParams) (pgtype.UUID, error) {
	for _, g := range f.goals {
		if pgconv.ParseUUIDToPgType(g.companyID) == arg.CompanyID && g.row.Metric == string(arg.Metric) &&
			g.row.UserID == arg.UserID && g.row.PeriodStart == arg.PeriodStart {
			return pgtype.UUID{}, &pgconn.PgError{Code: "23505"}
		}
	}
	id := uuid.New()
	name := ""
	if arg.UserID.Valid {
		name = f.users[pgconv.PgUUIDToUUID(arg.UserID)].Name
	}
	now := pgconv.TimeToPgTimestamptz(time.Now())
	f.goals[id] = &fakeGoal{companyID: pgconv.PgUUIDToUUID(arg.CompanyID), row: db.ListGoalsRow{
		ID: pgconv.ParseUUIDToPgType(id), UserID: arg.UserID, UserName: name, Metric: string(arg.Metric),
		PeriodStart: arg.PeriodStart, PeriodEnd: arg.PeriodEnd, TargetValue: pgconv.PgNumericToFloat64(arg.TargetValue),
		Notes: arg.Notes, CreatedAt: now, UpdatedAt: now,
	}}
	return pgconv.ParseUUIDToPgType(id), nil
}

func (f *fakeRepo) find(id, companyID pgtype.UUID) *fakeGoal {
	g, ok := f.goals[pgconv.PgUUIDToUUID(id)]
	if !ok || pgconv.ParseUUIDToPgType(g.companyID) != companyID {
		return nil
	}
	return g
}

func (f *fakeRepo) UpdateGoal(_ context.Context, arg db.UpdateGoalParams) (int64, error) {
	g := f.find(arg.ID, arg.CompanyID)
	if g == nil {
		return 0, nil
	}
	g.row.TargetValue = pgconv.PgNumericToFloat64(arg.TargetValue)
	g.row.Notes = arg.Notes
	return 1, nil
}

func (f *fakeRepo) DeleteGoal(_ context.Context, arg db.DeleteGoalParams) (int64, error) {
	if f.find(arg.ID, arg.CompanyID) == nil {
		return 0, nil
	}
	delete(f.goals, pgconv.PgUUIDToUUID(arg.ID))
	return 1, nil
}

func (f *fakeRepo) GetGoal(_ context.Context, arg db.GetGoalParams) (db.GetGoalRow, error) {
	g := f.find(arg.ID, arg.CompanyID)
	if g == nil {
		return db.GetGoalRow{}, pgx.ErrNoRows
	}
	return db.GetGoalRow(g.row), nil
}

func (f *fakeRepo) ListGoals(_ context.Context, arg db.ListGoalsParams) ([]db.ListGoalsRow, error) {
	out := []db.ListGoalsRow{}
	for _, g := range f.goals {
		r := g.row
		if pgconv.ParseUUIDToPgType(g.companyID) != arg.CompanyID ||
			r.PeriodStart.Time.Before(arg.StartDate.Time) || !r.PeriodStart.Time.Before(arg.EndDate.Time) {
			continue
		}
		if arg.Scope.Valid && (arg.Scope.String == domain.ScopeCompany) == r.UserID.Valid {
			continue
		}
		if arg.UserID.Valid && r.UserID != arg.UserID {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func (f *fakeRepo) GetGoalCompanyUser(_ context.Context, arg db.GetGoalCompanyUserParams) (db.GetGoalCompanyUserRow, error) {
	id := pgconv.PgUUIDToUUID(arg.ID)
	u, ok := f.users[id]
	if !ok || pgconv.ParseUUIDToPgType(f.userCo[id]) != arg.CompanyID {
		return db.GetGoalCompanyUserRow{}, pgx.ErrNoRows
	}
	return db.GetGoalCompanyUserRow{ID: u.ID, Name: u.Name}, nil
}

func (f *fakeRepo) ListGoalCompanyUsers(_ context.Context, companyID pgtype.UUID) ([]db.ListGoalCompanyUsersRow, error) {
	out := []db.ListGoalCompanyUsersRow{}
	for id, u := range f.users {
		if pgconv.ParseUUIDToPgType(f.userCo[id]) == companyID {
			out = append(out, u)
		}
	}
	return out, nil
}

func (f *fakeRepo) GetGoalCompanyTimezone(context.Context, pgtype.UUID) (string, error) {
	return f.tz, nil
}

func (f *fakeRepo) GetGoalSalesTotalsByUser(_ context.Context, arg db.GetGoalSalesTotalsByUserParams) ([]db.GetGoalSalesTotalsByUserRow, error) {
	f.calls++
	f.lastTotal = arg
	return f.totals[arg.StartDate.Time], nil
}

// Agora: 10/12/2026 12:00 em São Paulo
var testNow = time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)

func newTestService(repo *fakeRepo) *Service {
	s := NewService(repo)
	s.now = func() time.Time { return testNow }
	return s
}

func dec2026() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }

func TestCreateAndProgress(t *testing.T) {
	repo := newFakeRepo()
	company := uuid.New()
	admin := uuid.New()
	seller := repo.addUser(company, "Ana")
	other := repo.addUser(company, "Bruno")
	repo.totals[dec2026()] = []db.GetGoalSalesTotalsByUserRow{
		{UserID: pgconv.ParseUUIDToPgType(seller), SalesCount: 8, GrossRevenue: 6000, ReturnedAmount: 1000},
		{UserID: pgconv.ParseUUIDToPgType(other), SalesCount: 2, GrossRevenue: 1000},
	}
	s := newTestService(repo)
	ctx := context.Background()

	userGoal, err := s.Create(ctx, company, admin, domain.CreateGoalRequest{
		Metric: domain.MetricRevenue, Scope: domain.ScopeUser, UserID: &seller, Month: "2026-12", TargetValue: 15500,
	})
	if err != nil {
		t.Fatal(err)
	}
	if userGoal.Scope != domain.ScopeUser || userGoal.UserName != "Ana" || userGoal.PeriodStart != "2026-12-01" || userGoal.PeriodEnd != "2026-12-31" {
		t.Fatalf("meta: %+v", userGoal)
	}
	// Líquido 5000 em 10 dias -> projeção 15500 (100%)
	if userGoal.Totals.NetRevenue != 5000 || userGoal.Progress.Achieved != 5000 || userGoal.Progress.Projected != 15500 ||
		userGoal.Progress.ProjectedPercent != 100 || userGoal.Progress.DaysElapsed != 10 {
		t.Fatalf("andamento: %+v %+v", userGoal.Totals, userGoal.Progress)
	}
	if repo.lastTotal.Tz != "America/Sao_Paulo" || !repo.lastTotal.EndDate.Time.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("consulta do realizado: %+v", repo.lastTotal)
	}

	companyGoal, err := s.Create(ctx, company, admin, domain.CreateGoalRequest{
		Metric: domain.MetricSalesCount, Scope: domain.ScopeCompany, Month: "2026-12", TargetValue: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Empresa soma todos os vendedores: 10 vendas
	if companyGoal.UserID != nil || companyGoal.Progress.Achieved != 10 || companyGoal.Progress.Percent != 50 {
		t.Fatalf("meta da empresa: %+v", companyGoal.Progress)
	}

	_, err = s.Create(ctx, company, admin, domain.CreateGoalRequest{
		Metric: domain.MetricSalesCount, Scope: domain.ScopeCompany, Month: "2026-12", TargetValue: 30,
	})
	if !errors.Is(err, domain.ErrGoalAlreadyExists) {
		t.Fatalf("duplicada: %v", err)
	}
}

func TestCreateRejectsUserFromAnotherCompany(t *testing.T) {
	repo := newFakeRepo()
	company := uuid.New()
	stranger := repo.addUser(uuid.New(), "Outro")
	s := newTestService(repo)

	_, err := s.Create(context.Background(), company, uuid.New(), domain.CreateGoalRequest{
		Metric: domain.MetricRevenue, Scope: domain.ScopeUser, UserID: &stranger, Month: "2026-12", TargetValue: 100,
	})
	if !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("esperado ErrUserNotFound, veio %v", err)
	}
	if len(repo.goals) != 0 {
		t.Fatal("não deveria gravar a meta")
	}
}

func TestUpdateAndDelete(t *testing.T) {
	repo := newFakeRepo()
	company := uuid.New()
	s := newTestService(repo)
	ctx := context.Background()

	g, err := s.Create(ctx, company, uuid.New(), domain.CreateGoalRequest{
		Metric: domain.MetricSalesCount, Scope: domain.ScopeCompany, Month: "2026-12", TargetValue: 10,
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.Update(ctx, company, uuid.New(), g.ID, domain.UpdateGoalRequest{TargetValue: 12.5}); !errors.Is(err, domain.ErrTargetNotInteger) {
		t.Fatalf("quantidade fracionada: %v", err)
	}
	notes := "revisada"
	updated, err := s.Update(ctx, company, uuid.New(), g.ID, domain.UpdateGoalRequest{TargetValue: 40, Notes: &notes})
	if err != nil {
		t.Fatal(err)
	}
	if updated.TargetValue != 40 || updated.Notes == nil || *updated.Notes != "revisada" {
		t.Fatalf("alterada: %+v", updated)
	}

	// Outra empresa não enxerga nem altera
	if _, err := s.Get(ctx, uuid.New(), g.ID); !errors.Is(err, domain.ErrGoalNotFound) {
		t.Fatalf("get de outra empresa: %v", err)
	}
	if err := s.Delete(ctx, uuid.New(), g.ID); !errors.Is(err, domain.ErrGoalNotFound) {
		t.Fatalf("delete de outra empresa: %v", err)
	}

	if err := s.Delete(ctx, company, g.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, company, g.ID); !errors.Is(err, domain.ErrGoalNotFound) {
		t.Fatalf("depois de excluir: %v", err)
	}
}

func TestMineReturnsCompanyAndOwnGoalsOnly(t *testing.T) {
	repo := newFakeRepo()
	company := uuid.New()
	admin := uuid.New()
	me := repo.addUser(company, "Ana")
	other := repo.addUser(company, "Bruno")
	s := newTestService(repo)
	ctx := context.Background()

	for _, req := range []domain.CreateGoalRequest{
		{Metric: domain.MetricRevenue, Scope: domain.ScopeCompany, Month: "2026-12", TargetValue: 50000},
		{Metric: domain.MetricRevenue, Scope: domain.ScopeUser, UserID: &me, Month: "2026-12", TargetValue: 10000},
		{Metric: domain.MetricRevenue, Scope: domain.ScopeUser, UserID: &other, Month: "2026-12", TargetValue: 10000},
		{Metric: domain.MetricRevenue, Scope: domain.ScopeUser, UserID: &me, Month: "2027-01", TargetValue: 10000},
	} {
		if _, err := s.Create(ctx, company, admin, req); err != nil {
			t.Fatal(err)
		}
	}
	repo.calls = 0

	// Sem mês: usa o mês atual no fuso da empresa
	resp, err := s.Mine(ctx, company, me, "")
	if err != nil {
		t.Fatal(err)
	}
	if resp.Month != "2026-12" || len(resp.Company) != 1 || len(resp.Mine) != 1 || *resp.Mine[0].UserID != me {
		t.Fatalf("minhas metas: %+v", resp)
	}
	if repo.calls != 1 {
		t.Fatalf("realizado do mesmo mês deveria ser consultado uma vez, foi %d", repo.calls)
	}

	if _, err := s.Mine(ctx, company, me, "12/2026"); !errors.Is(err, domain.ErrInvalidMonth) {
		t.Fatalf("mês inválido: %v", err)
	}
}

func TestCurrentMonthFollowsCompanyTimezone(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	// 01/01/2027 01:00 UTC ainda é dezembro em São Paulo
	s.now = func() time.Time { return time.Date(2027, 1, 1, 1, 0, 0, 0, time.UTC) }
	resp, err := s.Mine(context.Background(), uuid.New(), uuid.New(), "")
	if err != nil {
		t.Fatal(err)
	}
	if resp.Month != "2026-12" {
		t.Fatalf("mês atual = %s", resp.Month)
	}

	repo.tz = "Fuso/Invalido" // cai em São Paulo
	resp, err = s.Mine(context.Background(), uuid.New(), uuid.New(), "")
	if err != nil || resp.Month != "2026-12" {
		t.Fatalf("fuso inválido: %v %s", err, resp.Month)
	}
}

func TestUsersProgress(t *testing.T) {
	repo := newFakeRepo()
	company := uuid.New()
	admin := uuid.New()
	ana := repo.addUser(company, "Ana")
	bruno := repo.addUser(company, "Bruno")
	exSeller := uuid.New() // vendeu no mês mas não está mais ativo
	repo.totals[dec2026()] = []db.GetGoalSalesTotalsByUserRow{
		{UserID: pgconv.ParseUUIDToPgType(ana), SalesCount: 3, GrossRevenue: 3000},
		{UserID: pgconv.ParseUUIDToPgType(exSeller), SalesCount: 1, GrossRevenue: 500, ReturnedAmount: 100},
	}
	s := newTestService(repo)
	ctx := context.Background()

	for _, req := range []domain.CreateGoalRequest{
		{Metric: domain.MetricRevenue, Scope: domain.ScopeCompany, Month: "2026-12", TargetValue: 10000},
		{Metric: domain.MetricSalesCount, Scope: domain.ScopeUser, UserID: &ana, Month: "2026-12", TargetValue: 6},
	} {
		if _, err := s.Create(ctx, company, admin, req); err != nil {
			t.Fatal(err)
		}
	}

	resp, err := s.UsersProgress(ctx, company, "2026-12")
	if err != nil {
		t.Fatal(err)
	}
	if resp.CompanyTotals.SalesCount != 4 || resp.CompanyTotals.NetRevenue != 3400 {
		t.Fatalf("totais da empresa: %+v", resp.CompanyTotals)
	}
	if len(resp.CompanyGoals) != 1 || resp.CompanyGoals[0].Progress.Achieved != 3400 {
		t.Fatalf("metas da empresa: %+v", resp.CompanyGoals)
	}
	if len(resp.Users) != 2 {
		t.Fatalf("usuários: %+v", resp.Users)
	}
	for _, u := range resp.Users {
		switch u.UserID {
		case ana:
			if u.Totals.SalesCount != 3 || len(u.Goals) != 1 || u.Goals[0].Progress.Percent != 50 {
				t.Fatalf("Ana: %+v", u)
			}
		case bruno:
			if u.Totals.SalesCount != 0 || len(u.Goals) != 0 {
				t.Fatalf("Bruno: %+v", u)
			}
		default:
			t.Fatalf("usuário inesperado: %+v", u)
		}
	}

	if _, err := s.List(ctx, company, domain.ListFilter{Scope: "team"}); !errors.Is(err, domain.ErrInvalidScope) {
		t.Fatalf("escopo inválido: %v", err)
	}
	list, err := s.List(ctx, company, domain.ListFilter{Month: "2026-12", Scope: domain.ScopeUser})
	if err != nil || len(list) != 1 || list[0].Metric != domain.MetricSalesCount {
		t.Fatalf("lista de usuários: %v %+v", err, list)
	}
}
