package service

import (
	"context"
	"errors"
	"time"

	pgconv "github.com/ProTrack-Solutions/protrack-api/internal/adapters/pgtype"
	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	"github.com/ProTrack-Solutions/protrack-api/internal/goals/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	defaultTimezone = "America/Sao_Paulo"
	// Código do Postgres para violação de unique (meta duplicada)
	uniqueViolation = "23505"
)

type Repository interface {
	CreateGoal(ctx context.Context, arg db.CreateGoalParams) (pgtype.UUID, error)
	UpdateGoal(ctx context.Context, arg db.UpdateGoalParams) (int64, error)
	DeleteGoal(ctx context.Context, arg db.DeleteGoalParams) (int64, error)
	GetGoal(ctx context.Context, arg db.GetGoalParams) (db.GetGoalRow, error)
	ListGoals(ctx context.Context, arg db.ListGoalsParams) ([]db.ListGoalsRow, error)
	GetGoalCompanyUser(ctx context.Context, arg db.GetGoalCompanyUserParams) (db.GetGoalCompanyUserRow, error)
	ListGoalCompanyUsers(ctx context.Context, companyID pgtype.UUID) ([]db.ListGoalCompanyUsersRow, error)
	GetGoalCompanyTimezone(ctx context.Context, companyID pgtype.UUID) (string, error)
	GetGoalSalesTotalsByUser(ctx context.Context, arg db.GetGoalSalesTotalsByUserParams) ([]db.GetGoalSalesTotalsByUserRow, error)
}

type Service struct {
	repo Repository
	now  func() time.Time
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo, now: time.Now}
}

// Create cadastra uma meta mensal da empresa ou de um usuário dela.
func (s *Service) Create(ctx context.Context, companyID, adminID uuid.UUID, req domain.CreateGoalRequest) (domain.GoalResponse, error) {
	period, err := req.Validate()
	if err != nil {
		return domain.GoalResponse{}, err
	}
	if req.Scope == domain.ScopeUser {
		if err := s.ensureCompanyUser(ctx, companyID, *req.UserID); err != nil {
			return domain.GoalResponse{}, err
		}
	}

	id, err := s.repo.CreateGoal(ctx, db.CreateGoalParams{
		CompanyID:   pgconv.ParseUUIDToPgType(companyID),
		UserID:      pgconv.OptionalPtrUUIDToPgType(req.UserID),
		Metric:      db.GoalMetric(req.Metric),
		PeriodStart: pgconv.ToPgDate(period.Start),
		PeriodEnd:   pgconv.ToPgDate(period.End),
		TargetValue: pgconv.Float64ToPgNumeric(req.TargetValue),
		Notes:       pgconv.ParseStringPtrToPgText(req.Notes),
		CreatedBy:   pgconv.ParseUUIDToPgType(adminID),
	})
	if isUniqueViolation(err) {
		return domain.GoalResponse{}, domain.ErrGoalAlreadyExists
	}
	if err != nil {
		return domain.GoalResponse{}, err
	}
	return s.Get(ctx, companyID, pgconv.PgUUIDToUUID(id))
}

// Update altera o valor da meta e a observação.
func (s *Service) Update(ctx context.Context, companyID, adminID, goalID uuid.UUID, req domain.UpdateGoalRequest) (domain.GoalResponse, error) {
	row, err := s.getRow(ctx, companyID, goalID)
	if err != nil {
		return domain.GoalResponse{}, err
	}
	if err := req.Validate(row.Metric); err != nil {
		return domain.GoalResponse{}, err
	}
	affected, err := s.repo.UpdateGoal(ctx, db.UpdateGoalParams{
		TargetValue: pgconv.Float64ToPgNumeric(req.TargetValue),
		Notes:       pgconv.ParseStringPtrToPgText(req.Notes),
		UpdatedBy:   pgconv.ParseUUIDToPgType(adminID),
		ID:          pgconv.ParseUUIDToPgType(goalID),
		CompanyID:   pgconv.ParseUUIDToPgType(companyID),
	})
	if err != nil {
		return domain.GoalResponse{}, err
	}
	if affected == 0 {
		return domain.GoalResponse{}, domain.ErrGoalNotFound
	}
	return s.Get(ctx, companyID, goalID)
}

func (s *Service) Delete(ctx context.Context, companyID, goalID uuid.UUID) error {
	affected, err := s.repo.DeleteGoal(ctx, db.DeleteGoalParams{
		ID:        pgconv.ParseUUIDToPgType(goalID),
		CompanyID: pgconv.ParseUUIDToPgType(companyID),
	})
	if err != nil {
		return err
	}
	if affected == 0 {
		return domain.ErrGoalNotFound
	}
	return nil
}

// Get devolve uma meta com o andamento.
func (s *Service) Get(ctx context.Context, companyID, goalID uuid.UUID) (domain.GoalResponse, error) {
	row, err := s.getRow(ctx, companyID, goalID)
	if err != nil {
		return domain.GoalResponse{}, err
	}
	calc, err := s.newCalculator(ctx, companyID)
	if err != nil {
		return domain.GoalResponse{}, err
	}
	return calc.goal(ctx, row)
}

// List lista as metas do mês (todas as da empresa, com filtros) com o andamento.
func (s *Service) List(ctx context.Context, companyID uuid.UUID, filter domain.ListFilter) ([]domain.GoalResponse, error) {
	if filter.Scope != "" && filter.Scope != domain.ScopeCompany && filter.Scope != domain.ScopeUser {
		return nil, domain.ErrInvalidScope
	}
	calc, err := s.newCalculator(ctx, companyID)
	if err != nil {
		return nil, err
	}
	period, err := calc.month(filter.Month)
	if err != nil {
		return nil, err
	}
	rows, err := s.listRows(ctx, companyID, period, filter.Scope, filter.UserID)
	if err != nil {
		return nil, err
	}
	return calc.goals(ctx, rows)
}

// Mine devolve as metas da empresa e as do próprio usuário no mês.
func (s *Service) Mine(ctx context.Context, companyID, userID uuid.UUID, month string) (domain.MyGoalsResponse, error) {
	calc, err := s.newCalculator(ctx, companyID)
	if err != nil {
		return domain.MyGoalsResponse{}, err
	}
	period, err := calc.month(month)
	if err != nil {
		return domain.MyGoalsResponse{}, err
	}
	companyRows, err := s.listRows(ctx, companyID, period, domain.ScopeCompany, nil)
	if err != nil {
		return domain.MyGoalsResponse{}, err
	}
	myRows, err := s.listRows(ctx, companyID, period, domain.ScopeUser, &userID)
	if err != nil {
		return domain.MyGoalsResponse{}, err
	}
	company, err := calc.goals(ctx, companyRows)
	if err != nil {
		return domain.MyGoalsResponse{}, err
	}
	mine, err := calc.goals(ctx, myRows)
	if err != nil {
		return domain.MyGoalsResponse{}, err
	}
	return domain.MyGoalsResponse{Month: period.Month(), Company: company, Mine: mine}, nil
}

// UsersProgress monta o acompanhamento do mês para o admin: realizado e metas
// da empresa e de cada usuário ativo (e de quem tem meta no mês, mesmo inativo).
func (s *Service) UsersProgress(ctx context.Context, companyID uuid.UUID, month string) (domain.UsersProgressResponse, error) {
	calc, err := s.newCalculator(ctx, companyID)
	if err != nil {
		return domain.UsersProgressResponse{}, err
	}
	period, err := calc.month(month)
	if err != nil {
		return domain.UsersProgressResponse{}, err
	}
	rows, err := s.listRows(ctx, companyID, period, "", nil)
	if err != nil {
		return domain.UsersProgressResponse{}, err
	}
	goals, err := calc.goals(ctx, rows)
	if err != nil {
		return domain.UsersProgressResponse{}, err
	}
	totals, err := calc.totals(ctx, period)
	if err != nil {
		return domain.UsersProgressResponse{}, err
	}
	users, err := s.repo.ListGoalCompanyUsers(ctx, pgconv.ParseUUIDToPgType(companyID))
	if err != nil {
		return domain.UsersProgressResponse{}, err
	}

	resp := domain.UsersProgressResponse{
		Month:         period.Month(),
		CompanyTotals: totals.company,
		CompanyGoals:  []domain.GoalResponse{},
		Users:         make([]domain.UserProgress, 0, len(users)),
	}
	index := map[uuid.UUID]int{}
	for _, u := range users {
		id := pgconv.PgUUIDToUUID(u.ID)
		index[id] = len(resp.Users)
		resp.Users = append(resp.Users, domain.UserProgress{
			UserID: id, Name: u.Name, Role: u.Role, Totals: totals.byUser[id], Goals: []domain.GoalResponse{},
		})
	}
	for _, g := range goals {
		if g.UserID == nil {
			resp.CompanyGoals = append(resp.CompanyGoals, g)
			continue
		}
		i, ok := index[*g.UserID]
		if !ok {
			i = len(resp.Users)
			index[*g.UserID] = i
			resp.Users = append(resp.Users, domain.UserProgress{
				UserID: *g.UserID, Name: g.UserName, Totals: totals.byUser[*g.UserID], Goals: []domain.GoalResponse{},
			})
		}
		resp.Users[i].Goals = append(resp.Users[i].Goals, g)
	}
	return resp, nil
}

func (s *Service) ensureCompanyUser(ctx context.Context, companyID, userID uuid.UUID) error {
	_, err := s.repo.GetGoalCompanyUser(ctx, db.GetGoalCompanyUserParams{
		ID:        pgconv.ParseUUIDToPgType(userID),
		CompanyID: pgconv.ParseUUIDToPgType(companyID),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrUserNotFound
	}
	return err
}

func (s *Service) getRow(ctx context.Context, companyID, goalID uuid.UUID) (db.ListGoalsRow, error) {
	row, err := s.repo.GetGoal(ctx, db.GetGoalParams{
		ID:        pgconv.ParseUUIDToPgType(goalID),
		CompanyID: pgconv.ParseUUIDToPgType(companyID),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.ListGoalsRow{}, domain.ErrGoalNotFound
	}
	if err != nil {
		return db.ListGoalsRow{}, err
	}
	return goalRow(row), nil
}

func (s *Service) listRows(ctx context.Context, companyID uuid.UUID, period domain.Period, scope string, userID *uuid.UUID) ([]db.ListGoalsRow, error) {
	return s.repo.ListGoals(ctx, db.ListGoalsParams{
		CompanyID: pgconv.ParseUUIDToPgType(companyID),
		StartDate: pgconv.ToPgDate(period.Start),
		EndDate:   pgconv.ToPgDate(period.EndExclusive()),
		Scope:     pgtype.Text{String: scope, Valid: scope != ""},
		UserID:    pgconv.OptionalPtrUUIDToPgType(userID),
	})
}

// goalRow usa o mesmo formato da listagem para GetGoal
func goalRow(r db.GetGoalRow) db.ListGoalsRow {
	return db.ListGoalsRow(r)
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == uniqueViolation
}

// periodTotals é o realizado de um período, por usuário e somado na empresa.
type periodTotals struct {
	company domain.SalesTotals
	byUser  map[uuid.UUID]domain.SalesTotals
}

// calculator calcula o andamento das metas de uma empresa numa requisição,
// guardando o realizado de cada período para não repetir a consulta.
type calculator struct {
	repo      Repository
	companyID uuid.UUID
	tz        string
	today     time.Time
	cache     map[domain.Period]periodTotals
}

func (s *Service) newCalculator(ctx context.Context, companyID uuid.UUID) (*calculator, error) {
	tz, err := s.repo.GetGoalCompanyTimezone(ctx, pgconv.ParseUUIDToPgType(companyID))
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		tz = defaultTimezone
		loc, _ = time.LoadLocation(tz)
	}
	return &calculator{
		repo:      s.repo,
		companyID: companyID,
		tz:        tz,
		today:     domain.LocalDate(s.now(), loc),
		cache:     map[domain.Period]periodTotals{},
	}, nil
}

// month interpreta "AAAA-MM"; vazio é o mês atual no fuso da empresa.
func (c *calculator) month(month string) (domain.Period, error) {
	if month == "" {
		return domain.MonthPeriod(c.today), nil
	}
	return domain.ParseMonth(month)
}

func (c *calculator) totals(ctx context.Context, p domain.Period) (periodTotals, error) {
	key := p
	if t, ok := c.cache[key]; ok {
		return t, nil
	}
	rows, err := c.repo.GetGoalSalesTotalsByUser(ctx, db.GetGoalSalesTotalsByUserParams{
		CompanyID: pgconv.ParseUUIDToPgType(c.companyID),
		Tz:        c.tz,
		StartDate: pgconv.ToPgDate(p.Start),
		EndDate:   pgconv.ToPgDate(p.EndExclusive()),
	})
	if err != nil {
		return periodTotals{}, err
	}
	t := periodTotals{byUser: make(map[uuid.UUID]domain.SalesTotals, len(rows))}
	for _, r := range rows {
		ut := domain.NewSalesTotals(int(r.SalesCount), r.GrossRevenue, r.ReturnedAmount)
		t.byUser[pgconv.PgUUIDToUUID(r.UserID)] = ut
		t.company = t.company.Add(ut)
	}
	c.cache[key] = t
	return t, nil
}

func (c *calculator) goals(ctx context.Context, rows []db.ListGoalsRow) ([]domain.GoalResponse, error) {
	out := make([]domain.GoalResponse, 0, len(rows))
	for _, r := range rows {
		g, err := c.goal(ctx, r)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, nil
}

func (c *calculator) goal(ctx context.Context, r db.ListGoalsRow) (domain.GoalResponse, error) {
	period := domain.Period{Start: pgconv.FromPgDate(r.PeriodStart), End: pgconv.FromPgDate(r.PeriodEnd)}
	totals, err := c.totals(ctx, period)
	if err != nil {
		return domain.GoalResponse{}, err
	}

	g := domain.GoalResponse{
		ID:          pgconv.PgUUIDToUUID(r.ID),
		Metric:      r.Metric,
		Scope:       domain.ScopeCompany,
		Month:       period.Month(),
		PeriodStart: period.Start.Format("2006-01-02"),
		PeriodEnd:   period.End.Format("2006-01-02"),
		TargetValue: r.TargetValue,
		Notes:       pgconv.ParsePgTextToStringPtr(r.Notes),
		CreatedAt:   pgconv.PgTimestamptzToTime(r.CreatedAt),
		UpdatedAt:   pgconv.PgTimestamptzToTime(r.UpdatedAt),
		Totals:      totals.company,
	}
	if r.UserID.Valid {
		id := pgconv.PgUUIDToUUID(r.UserID)
		g.Scope = domain.ScopeUser
		g.UserID = &id
		g.UserName = r.UserName
		g.Totals = totals.byUser[id]
	}
	g.Progress = domain.CalculateProgress(r.TargetValue, g.Totals.Achieved(r.Metric), period, c.today)
	return g, nil
}
