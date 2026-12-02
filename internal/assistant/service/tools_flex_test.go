package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/ProTrack-Solutions/protrack-api/internal/assistant/domain"
	"github.com/google/uuid"
)

type fakeFlex struct {
	got   domain.FlexQuery
	rows  []domain.FlexRow
	total domain.FlexRow
}

func (f *fakeFlex) FlexSales(_ context.Context, q domain.FlexQuery) ([]domain.FlexRow, domain.FlexRow, error) {
	f.got = q
	return f.rows, f.total, nil
}

func flexService(f FlexSalesQuerier) *Service {
	r := &fakeReports{now: time.Date(2026, 11, 20, 15, 0, 0, 0, time.UTC)}
	return NewService(&fakeLLM{}, Deps{Reports: r, Settings: fakeSettings{v: 5}, Flex: f}, Config{})
}

func TestFlexSales_ParsesArgs(t *testing.T) {
	f := &fakeFlex{
		rows:  []domain.FlexRow{{Groups: []string{"pix", "6"}, Values: []float64{1234.567, 10}}},
		total: domain.FlexRow{Values: []float64{5000, 40}},
	}
	out, err := flexService(f).toolFlexSales(context.Background(), uuid.New(), toolArgs{
		"metricas":          []any{"receita", "vendas", "receita"}, // sinônimo + repetido
		"agrupar_por":       "pagamento, dia_semana",               // texto com vírgula
		"filtro_pagamento":  "Cartão de Crédito",
		"filtro_dia_semana": "sábado",
		"filtro_vendedor":   "Marcos",
		"data_inicio":       "2026-10-01",
		"data_fim":          "2026-10-31",
		"ordenar_por":       "vendas",
		"ordem":             "asc",
		"limite":            500.0,
	})
	if err != nil {
		t.Fatal(err)
	}
	q := f.got
	if len(q.Metrics) != 2 || q.Metrics[0] != "faturamento" || q.Metrics[1] != "vendas" {
		t.Fatalf("métricas = %v", q.Metrics)
	}
	if len(q.GroupBy) != 2 || q.GroupBy[0] != "forma_pagamento" || q.GroupBy[1] != "dia_semana" {
		t.Fatalf("agrupamento = %v", q.GroupBy)
	}
	if q.Filters["forma_pagamento"] != "credit_card" || q.Filters["dia_semana"] != "6" || q.Filters["vendedor"] != "Marcos" {
		t.Fatalf("filtros = %v", q.Filters)
	}
	if q.Start.Format(dateLayout) != "2026-10-01" || q.End.Format(dateLayout) != "2026-11-01" || q.OrderBy != "vendas" || !q.Asc || q.Limit != domain.FlexMaxLimit {
		t.Fatalf("consulta = %+v", q)
	}

	m := out.(map[string]any)
	line := m["linhas"].([][]any)[0]
	// Rótulos legíveis para a IA
	if line[0] != "Pix" || line[1] != "sábado" || line[2] != 1234.57 {
		t.Fatalf("linha = %v", line)
	}
	if m["total_geral"].(map[string]any)["Faturamento"] != 5000.0 {
		t.Fatalf("total = %v", m["total_geral"])
	}
}

func TestFlexSales_DefaultsAndErrors(t *testing.T) {
	f := &fakeFlex{}
	s := flexService(f)
	if _, err := s.toolFlexSales(context.Background(), uuid.New(), toolArgs{}); err != nil {
		t.Fatal(err)
	}
	// Padrão: faturamento do mês atual até hoje, sem agrupar
	if len(f.got.Metrics) != 1 || f.got.Metrics[0] != "faturamento" || f.got.Start.Format(dateLayout) != "2026-11-01" ||
		f.got.End.Format(dateLayout) != "2026-11-21" || len(f.got.GroupBy) != 0 {
		t.Fatalf("padrão = %+v", f.got)
	}

	for name, args := range map[string]toolArgs{
		"métrica inválida":     {"metricas": []any{"salario"}},
		"agrupamento inválido": {"agrupar_por": []any{"company_id"}},
		"agrupamentos demais":  {"agrupar_por": []any{"produto", "mes", "vendedor"}},
		"pagamento inválido":   {"filtro_pagamento": "bitcoin"},
		"período invertido":    {"data_inicio": "2026-11-10", "data_fim": "2026-11-01"},
		"período longo":        {"data_inicio": "2020-01-01", "data_fim": "2026-11-01"},
		"dia inválido":         {"filtro_dia_semana": "feriado"},
	} {
		if _, err := s.toolFlexSales(context.Background(), uuid.New(), args); err == nil {
			t.Errorf("%s: deveria dar erro", name)
		}
	}
}

func TestParseFlexibleDate(t *testing.T) {
	cases := []struct {
		in   string
		end  bool
		want string
	}{
		{"2026-11-05", false, "2026-11-05"},
		{"05/11/2026", false, "2026-11-05"},
		{"2026-11", false, "2026-11-01"},
		{"2026-11", true, "2026-11-30"},
		{"2026-02", true, "2026-02-28"},
	}
	for _, c := range cases {
		got, err := parseFlexibleDate(c.in, c.end)
		if err != nil || got.Format(dateLayout) != c.want {
			t.Errorf("%q (fim=%v) = %v %v, esperava %s", c.in, c.end, got, err, c.want)
		}
	}
	if _, err := parseFlexibleDate("novembro", false); err == nil {
		t.Error("texto livre deveria dar erro")
	}
}

func TestFlexScope(t *testing.T) {
	q := domain.FlexQuery{
		Filters: map[string]string{"forma_pagamento": "pix", "dia_semana": "6"},
		GroupBy: []string{"categoria"},
	}
	got := flexScope(q)
	for _, want := range []string{"TODOS os vendedores", "TODOS os clientes", "pagamento Pix", "só sábado", "separado por Categoria"} {
		if !strings.Contains(got, want) {
			t.Errorf("escopo sem %q: %s", want, got)
		}
	}
	q = domain.FlexQuery{Filters: map[string]string{"vendedor": "Marcos"}}
	if got := flexScope(q); !strings.Contains(got, `vendedor contendo "Marcos"`) || strings.Contains(got, "TODOS os vendedores") {
		t.Errorf("escopo com vendedor = %s", got)
	}
}
