package domain

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func date(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func TestParseMonth(t *testing.T) {
	p, err := ParseMonth("2026-02")
	if err != nil {
		t.Fatal(err)
	}
	if !p.Start.Equal(date(2026, 2, 1)) || !p.End.Equal(date(2026, 2, 28)) {
		t.Fatalf("período errado: %v a %v", p.Start, p.End)
	}
	if p.Days() != 28 || !p.EndExclusive().Equal(date(2026, 3, 1)) || p.Month() != "2026-02" {
		t.Fatalf("dias=%d fim exclusivo=%v mês=%s", p.Days(), p.EndExclusive(), p.Month())
	}

	leap, _ := ParseMonth("2028-02")
	if leap.Days() != 29 {
		t.Fatalf("fevereiro bissexto com %d dias", leap.Days())
	}

	for _, bad := range []string{"", "2026-13", "2026/01", "26-01", "1999-12", "2026-1-01"} {
		if _, err := ParseMonth(bad); !errors.Is(err, ErrInvalidMonth) {
			t.Errorf("%q deveria ser inválido, veio %v", bad, err)
		}
	}
}

func TestLocalDateUsesCompanyTimezone(t *testing.T) {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Skip("tzdata indisponível")
	}
	// 01/01 01:00 UTC ainda é 31/12 em São Paulo
	got := LocalDate(time.Date(2027, 1, 1, 1, 0, 0, 0, time.UTC), loc)
	if !got.Equal(date(2026, 12, 31)) {
		t.Fatalf("data local = %v", got)
	}
}

func TestValidateTarget(t *testing.T) {
	cases := []struct {
		metric string
		value  float64
		want   error
	}{
		{MetricRevenue, 1500.50, nil},
		{MetricRevenue, 0, ErrInvalidTarget},
		{MetricRevenue, -10, ErrInvalidTarget},
		{MetricRevenue, 0.001, ErrInvalidTarget}, // vira 0,00 ao gravar
		{MetricRevenue, MaxTargetValue + 1, ErrTargetTooLarge},
		{MetricSalesCount, 30, nil},
		{MetricSalesCount, 30.5, ErrTargetNotInteger},
	}
	for _, c := range cases {
		if err := ValidateTarget(c.metric, c.value); !errors.Is(err, c.want) {
			t.Errorf("%s %v: esperado %v, veio %v", c.metric, c.value, c.want, err)
		}
	}
}

func TestCreateGoalRequestValidate(t *testing.T) {
	uid := uuid.New()
	notes := "  meta de natal  "
	ok := CreateGoalRequest{Metric: MetricRevenue, Scope: ScopeUser, UserID: &uid, Month: "2026-12", TargetValue: 10000, Notes: &notes}
	p, err := ok.Validate()
	if err != nil {
		t.Fatal(err)
	}
	if p.Month() != "2026-12" || ok.Notes == nil || *ok.Notes != "meta de natal" {
		t.Fatalf("período %s, notas %v", p.Month(), ok.Notes)
	}

	blank := "   "
	company := CreateGoalRequest{Metric: MetricSalesCount, Scope: ScopeCompany, Month: "2026-12", TargetValue: 100, Notes: &blank}
	if _, err := company.Validate(); err != nil || company.Notes != nil {
		t.Fatalf("meta da empresa: err=%v notas=%v", err, company.Notes)
	}

	nilID := uuid.Nil
	bad := []struct {
		req  CreateGoalRequest
		want error
	}{
		{CreateGoalRequest{Metric: "profit", Scope: ScopeCompany, Month: "2026-12", TargetValue: 1}, ErrInvalidMetric},
		{CreateGoalRequest{Metric: MetricRevenue, Scope: "team", Month: "2026-12", TargetValue: 1}, ErrInvalidScope},
		{CreateGoalRequest{Metric: MetricRevenue, Scope: ScopeUser, Month: "2026-12", TargetValue: 1}, ErrUserRequired},
		{CreateGoalRequest{Metric: MetricRevenue, Scope: ScopeUser, UserID: &nilID, Month: "2026-12", TargetValue: 1}, ErrUserRequired},
		{CreateGoalRequest{Metric: MetricRevenue, Scope: ScopeCompany, UserID: &uid, Month: "2026-12", TargetValue: 1}, ErrUserNotAllowed},
		{CreateGoalRequest{Metric: MetricRevenue, Scope: ScopeCompany, Month: "2026-12", TargetValue: 0}, ErrInvalidTarget},
		{CreateGoalRequest{Metric: MetricRevenue, Scope: ScopeCompany, Month: "dezembro", TargetValue: 1}, ErrInvalidMonth},
	}
	for i, c := range bad {
		if _, err := c.req.Validate(); !errors.Is(err, c.want) {
			t.Errorf("caso %d: esperado %v, veio %v", i, c.want, err)
		}
	}
}

func TestSalesTotals(t *testing.T) {
	a := NewSalesTotals(3, 1000, 150.255)
	if a.NetRevenue != 849.75 || a.ReturnedAmount != 150.26 {
		t.Fatalf("totais: %+v", a)
	}
	sum := a.Add(NewSalesTotals(2, 500, 0))
	if sum.SalesCount != 5 || sum.GrossRevenue != 1500 || sum.NetRevenue != 1349.74 {
		t.Fatalf("soma: %+v", sum)
	}
	if sum.Achieved(MetricSalesCount) != 5 || sum.Achieved(MetricRevenue) != 1349.74 {
		t.Fatalf("realizado: %v / %v", sum.Achieved(MetricSalesCount), sum.Achieved(MetricRevenue))
	}
	// Mais devolução que venda no mês: o realizado não fica negativo
	neg := NewSalesTotals(0, 0, 200)
	if neg.NetRevenue != -200 || neg.Achieved(MetricRevenue) != 0 {
		t.Fatalf("negativo: %+v achieved=%v", neg, neg.Achieved(MetricRevenue))
	}
}

func TestCalculateProgressInProgress(t *testing.T) {
	p, _ := ParseMonth("2026-12") // 31 dias
	// Dia 10: 10 dias corridos, 22 restantes contando hoje
	pr := CalculateProgress(31000, 5000, p, date(2026, 12, 10))
	if pr.Status != StatusInProgress || pr.DaysElapsed != 10 || pr.DaysRemaining != 22 || pr.DaysTotal != 31 {
		t.Fatalf("dias: %+v", pr)
	}
	if pr.Percent != 16.13 || pr.Remaining != 26000 || pr.Reached {
		t.Fatalf("percentual/falta: %+v", pr)
	}
	// 5000 em 10 dias -> 500/dia * 31 = 15500
	if pr.Projected != 15500 || pr.ProjectedPercent != 50 {
		t.Fatalf("projeção: %+v", pr)
	}
	if pr.DailyNeeded != 1181.82 { // 26000 / 22
		t.Fatalf("por dia: %v", pr.DailyNeeded)
	}
}

func TestCalculateProgressBoundaries(t *testing.T) {
	p, _ := ParseMonth("2026-12")

	first := CalculateProgress(100, 4, p, date(2026, 12, 1))
	if first.DaysElapsed != 1 || first.DaysRemaining != 31 || first.Projected != 124 {
		t.Fatalf("primeiro dia: %+v", first)
	}

	last := CalculateProgress(100, 90, p, date(2026, 12, 31))
	if last.Status != StatusInProgress || last.DaysElapsed != 31 || last.DaysRemaining != 1 || last.Projected != 90 || last.DailyNeeded != 10 {
		t.Fatalf("último dia: %+v", last)
	}

	upcoming := CalculateProgress(3100, 0, p, date(2026, 11, 20))
	if upcoming.Status != StatusUpcoming || upcoming.DaysElapsed != 0 || upcoming.DaysRemaining != 31 ||
		upcoming.Projected != 0 || upcoming.DailyNeeded != 100 {
		t.Fatalf("futura: %+v", upcoming)
	}

	finished := CalculateProgress(100, 120, p, date(2027, 1, 5))
	if finished.Status != StatusFinished || finished.DaysElapsed != 31 || finished.DaysRemaining != 0 ||
		!finished.Reached || finished.Percent != 120 || finished.Remaining != 0 ||
		finished.Projected != 120 || finished.DailyNeeded != 0 {
		t.Fatalf("encerrada: %+v", finished)
	}
}
