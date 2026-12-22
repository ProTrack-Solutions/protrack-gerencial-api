package domain

import (
	"errors"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Tipos de meta
const (
	MetricRevenue    = "revenue"     // faturamento líquido (vendas válidas menos devoluções)
	MetricSalesCount = "sales_count" // quantidade de vendas válidas
)

// Escopo da meta: geral da empresa ou de um vendedor
const (
	ScopeCompany = "company"
	ScopeUser    = "user"
)

// Situação do período da meta em relação a hoje (no fuso da empresa)
const (
	StatusUpcoming   = "upcoming"
	StatusInProgress = "in_progress"
	StatusFinished   = "finished"
)

// MaxTargetValue cabe em NUMERIC(14, 2)
const MaxTargetValue = 999_999_999_999.99

var (
	ErrInvalidMetric     = errors.New("metric deve ser 'revenue' ou 'sales_count'")
	ErrInvalidScope      = errors.New("scope deve ser 'company' ou 'user'")
	ErrInvalidTarget     = errors.New("target_value deve ser maior que zero")
	ErrTargetTooLarge    = errors.New("target_value acima do limite permitido")
	ErrTargetNotInteger  = errors.New("meta de quantidade de vendas deve ser um número inteiro")
	ErrInvalidMonth      = errors.New("month deve estar no formato AAAA-MM")
	ErrUserRequired      = errors.New("user_id é obrigatório para meta de usuário")
	ErrUserNotAllowed    = errors.New("meta da empresa não pode ter user_id")
	ErrUserNotFound      = errors.New("usuário não encontrado nesta empresa")
	ErrGoalNotFound      = errors.New("meta não encontrada")
	ErrGoalAlreadyExists = errors.New("já existe uma meta deste tipo para este escopo e mês")
)

// Period é o intervalo da meta em datas locais da empresa (meia-noite UTC
// representando o dia), com o fim incluído.
type Period struct {
	Start time.Time
	End   time.Time
}

// ParseMonth converte "AAAA-MM" no período do primeiro ao último dia do mês.
func ParseMonth(month string) (Period, error) {
	t, err := time.Parse("2006-01", month)
	if err != nil || t.Year() < 2000 || t.Year() > 2100 {
		return Period{}, ErrInvalidMonth
	}
	return MonthPeriod(t), nil
}

// MonthPeriod devolve o mês da data informada (usa só ano e mês).
func MonthPeriod(t time.Time) Period {
	start := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	return Period{Start: start, End: start.AddDate(0, 1, -1)}
}

// EndExclusive é o dia seguinte ao fim, para filtros [início, fim).
func (p Period) EndExclusive() time.Time { return p.End.AddDate(0, 0, 1) }

// Days conta os dias do período, incluindo início e fim.
func (p Period) Days() int { return daysBetween(p.Start, p.End) + 1 }

// Month é o mês do início no formato AAAA-MM.
func (p Period) Month() string { return p.Start.Format("2006-01") }

// LocalDate converte um instante na data local (meia-noite UTC) do fuso.
func LocalDate(t time.Time, loc *time.Location) time.Time {
	l := t.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)
}

func daysBetween(a, b time.Time) int {
	return int(math.Round(b.Sub(a).Hours() / 24))
}

// CreateGoalRequest cadastra uma meta mensal. Hoje a API só aceita metas
// mensais; o banco guarda início e fim para permitir outros períodos depois.
type CreateGoalRequest struct {
	Metric      string     `json:"metric" binding:"required"` // revenue | sales_count
	Scope       string     `json:"scope" binding:"required"`  // company | user
	UserID      *uuid.UUID `json:"user_id"`                   // obrigatório quando scope = user
	Month       string     `json:"month" binding:"required"`  // AAAA-MM
	TargetValue float64    `json:"target_value"`
	Notes       *string    `json:"notes"`
}

// Validate confere os campos e devolve o período do mês informado.
func (r *CreateGoalRequest) Validate() (Period, error) {
	if r.Metric != MetricRevenue && r.Metric != MetricSalesCount {
		return Period{}, ErrInvalidMetric
	}
	switch r.Scope {
	case ScopeCompany:
		if r.UserID != nil {
			return Period{}, ErrUserNotAllowed
		}
	case ScopeUser:
		if r.UserID == nil || *r.UserID == uuid.Nil {
			return Period{}, ErrUserRequired
		}
	default:
		return Period{}, ErrInvalidScope
	}
	if err := ValidateTarget(r.Metric, r.TargetValue); err != nil {
		return Period{}, err
	}
	r.Notes = normalizeNotes(r.Notes)
	return ParseMonth(r.Month)
}

// UpdateGoalRequest altera só o valor e a observação. Para trocar tipo,
// escopo ou mês, exclua e crie outra meta.
type UpdateGoalRequest struct {
	TargetValue float64 `json:"target_value"`
	Notes       *string `json:"notes"`
}

func (r *UpdateGoalRequest) Validate(metric string) error {
	r.Notes = normalizeNotes(r.Notes)
	return ValidateTarget(metric, r.TargetValue)
}

// ValidateTarget exige valor positivo (com duas casas, como é gravado);
// quantidade de vendas precisa ser inteira.
func ValidateTarget(metric string, value float64) error {
	if math.IsNaN(value) || math.IsInf(value, 0) || round2(value) <= 0 {
		return ErrInvalidTarget
	}
	if value > MaxTargetValue {
		return ErrTargetTooLarge
	}
	if metric == MetricSalesCount && value != math.Trunc(value) {
		return ErrTargetNotInteger
	}
	return nil
}

func normalizeNotes(notes *string) *string {
	if notes == nil {
		return nil
	}
	n := strings.TrimSpace(*notes)
	if n == "" {
		return nil
	}
	return &n
}

// SalesTotals é o realizado de um vendedor (ou da empresa) no período.
type SalesTotals struct {
	SalesCount     int     `json:"sales_count"`
	GrossRevenue   float64 `json:"gross_revenue"`   // soma das vendas válidas
	ReturnedAmount float64 `json:"returned_amount"` // devoluções registradas no período
	NetRevenue     float64 `json:"net_revenue"`     // bruto menos devoluções
}

// NewSalesTotals calcula o líquido e arredonda os valores.
func NewSalesTotals(count int, gross, returned float64) SalesTotals {
	return SalesTotals{
		SalesCount:     count,
		GrossRevenue:   round2(gross),
		ReturnedAmount: round2(returned),
		NetRevenue:     round2(gross - returned),
	}
}

// Add soma dois realizados (usado para o total da empresa).
func (t SalesTotals) Add(o SalesTotals) SalesTotals {
	return NewSalesTotals(t.SalesCount+o.SalesCount, t.GrossRevenue+o.GrossRevenue, t.ReturnedAmount+o.ReturnedAmount)
}

// Achieved é o realizado que conta para a meta. Faturamento líquido negativo
// (mais devoluções que vendas no mês) conta como zero.
func (t SalesTotals) Achieved(metric string) float64 {
	if metric == MetricSalesCount {
		return float64(t.SalesCount)
	}
	return math.Max(t.NetRevenue, 0)
}

// Progress é o andamento calculado da meta.
type Progress struct {
	Achieved         float64 `json:"achieved"`
	Percent          float64 `json:"percent"`   // realizado / meta * 100 (pode passar de 100)
	Remaining        float64 `json:"remaining"` // quanto falta (0 se já bateu)
	Reached          bool    `json:"reached"`
	Projected        float64 `json:"projected"` // projeção linear até o fim do período
	ProjectedPercent float64 `json:"projected_percent"`
	DailyNeeded      float64 `json:"daily_needed"` // quanto falta por dia, contando hoje
	DaysTotal        int     `json:"days_total"`
	DaysElapsed      int     `json:"days_elapsed"`   // dias corridos, contando hoje
	DaysRemaining    int     `json:"days_remaining"` // dias que faltam, contando hoje
	Status           string  `json:"status"`         // upcoming | in_progress | finished
}

// CalculateProgress compara o realizado com a meta. today é a data local da
// empresa. A projeção é linear: média diária dos dias corridos (hoje incluído)
// vezes os dias do período. Antes do início não há projeção; depois do fim a
// projeção é o próprio realizado.
func CalculateProgress(target, achieved float64, p Period, today time.Time) Progress {
	total := p.Days()
	pr := Progress{
		Achieved:  round2(achieved),
		Remaining: round2(math.Max(target-achieved, 0)),
		Reached:   achieved >= target,
		DaysTotal: total,
	}
	if target > 0 {
		pr.Percent = round2(achieved / target * 100)
	}

	switch {
	case today.Before(p.Start):
		pr.Status = StatusUpcoming
		pr.DaysRemaining = total
		pr.Projected = pr.Achieved
	case today.After(p.End):
		pr.Status = StatusFinished
		pr.DaysElapsed = total
		pr.Projected = pr.Achieved
	default:
		pr.Status = StatusInProgress
		pr.DaysElapsed = daysBetween(p.Start, today) + 1
		pr.DaysRemaining = daysBetween(today, p.End) + 1
		pr.Projected = round2(achieved / float64(pr.DaysElapsed) * float64(total))
	}

	if pr.DaysRemaining > 0 {
		pr.DailyNeeded = round2(pr.Remaining / float64(pr.DaysRemaining))
	}
	if target > 0 {
		pr.ProjectedPercent = round2(pr.Projected / target * 100)
	}
	return pr
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// GoalResponse é a meta com o realizado e o andamento.
type GoalResponse struct {
	ID          uuid.UUID   `json:"id"`
	Metric      string      `json:"metric"`
	Scope       string      `json:"scope"`
	UserID      *uuid.UUID  `json:"user_id"`
	UserName    string      `json:"user_name,omitempty"`
	Month       string      `json:"month"`
	PeriodStart string      `json:"period_start"` // AAAA-MM-DD, data local da empresa
	PeriodEnd   string      `json:"period_end"`   // AAAA-MM-DD, incluído
	TargetValue float64     `json:"target_value"`
	Notes       *string     `json:"notes"`
	CreatedAt   time.Time   `json:"created_at"`
	UpdatedAt   time.Time   `json:"updated_at"`
	Totals      SalesTotals `json:"totals"`
	Progress    Progress    `json:"progress"`
}

// MyGoalsResponse é o que qualquer usuário vê: as metas da empresa e as dele.
type MyGoalsResponse struct {
	Month   string         `json:"month"`
	Company []GoalResponse `json:"company"`
	Mine    []GoalResponse `json:"mine"`
}

// UserProgress é um vendedor no acompanhamento do admin.
type UserProgress struct {
	UserID uuid.UUID      `json:"user_id"`
	Name   string         `json:"name"`
	Role   string         `json:"role,omitempty"`
	Totals SalesTotals    `json:"totals"`
	Goals  []GoalResponse `json:"goals"`
}

// UsersProgressResponse é o acompanhamento do mês: empresa e cada vendedor.
type UsersProgressResponse struct {
	Month         string         `json:"month"`
	CompanyTotals SalesTotals    `json:"company_totals"`
	CompanyGoals  []GoalResponse `json:"company_goals"`
	Users         []UserProgress `json:"users"`
}

// ListFilter filtra a listagem do admin.
type ListFilter struct {
	Month  string     // AAAA-MM; vazio = mês atual
	Scope  string     // company | user | vazio
	UserID *uuid.UUID // só metas deste usuário
}
