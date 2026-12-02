package repository

import (
	"strings"
	"testing"
	"time"

	"github.com/ProTrack-Solutions/protrack-api/internal/assistant/domain"
	"github.com/google/uuid"
)

func flexQuery() domain.FlexQuery {
	return domain.FlexQuery{
		CompanyID: uuid.New(),
		TZ:        "America/Sao_Paulo",
		Start:     time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		End:       time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Metrics:   []string{"faturamento", "lucro"},
		GroupBy:   []string{"categoria", "mes"},
		Filters:   map[string]string{},
		Limit:     10,
	}
}

func TestBuildFlexSQL_GroupedWithFilters(t *testing.T) {
	q := flexQuery()
	q.Filters["vendedor"] = "Marcos"
	q.Filters["forma_pagamento"] = "pix"
	q.OrderBy = "lucro"

	sql, args, err := buildFlexSQL(q, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"s.company_id = $1",
		"s.status <> 'canceled'",
		"AS g0", "AS g1", "AS m0", "AS m1",
		"GROUP BY 1, 2",
		"ORDER BY m1 DESC",
		"LIMIT 10",
		// filtros na ordem fixa de domain.FlexFilters: vendedor ($5) antes de pagamento ($6)
		"u.name ILIKE '%' || $5 || '%'",
		"s.payment_method::TEXT = $6",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("SQL sem %q:\n%s", want, sql)
		}
	}
	if len(args) != 6 || args[1] != "America/Sao_Paulo" || args[2] != "2026-11-01" || args[3] != "2026-12-01" || args[4] != "Marcos" || args[5] != "pix" {
		t.Fatalf("args = %v", args)
	}
	// Valores nunca entram no texto do SQL
	if strings.Contains(sql, "Marcos") {
		t.Fatal("valor de filtro não pode ir no SQL")
	}
}

func TestBuildFlexSQL_TotalsAndDefaults(t *testing.T) {
	q := flexQuery()
	sql, _, err := buildFlexSQL(q, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sql, "GROUP BY") || strings.Contains(sql, "AS g0") || strings.Contains(sql, "LIMIT") {
		t.Fatalf("total geral não agrupa:\n%s", sql)
	}

	// Tempo primeiro: ordem cronológica; dia_semana/hora como número
	q.GroupBy = []string{"mes"}
	if got := flexOrder(q); got != "g0 ASC" {
		t.Fatalf("ordem mês = %s", got)
	}
	q.GroupBy = []string{"hora"}
	if got := flexOrder(q); got != "g0::INT ASC" {
		t.Fatalf("ordem hora = %s", got)
	}
	q.GroupBy = []string{"produto"}
	if got := flexOrder(q); got != "m0 DESC" {
		t.Fatalf("ordem produto = %s", got)
	}
	q.Asc, q.OrderBy = true, "produto"
	if got := flexOrder(q); got != "g0 ASC" {
		t.Fatalf("ordem pedida = %s", got)
	}

	q.Limit = 0
	sql, _, _ = buildFlexSQL(q, true)
	if !strings.Contains(sql, "LIMIT 100") {
		t.Fatal("limite padrão deveria ser o máximo permitido")
	}
}

func TestBuildFlexSQL_RejectsUnknownPieces(t *testing.T) {
	q := flexQuery()
	q.Metrics = []string{"faturamento; DROP TABLE sales"}
	if _, _, err := buildFlexSQL(q, true); err == nil {
		t.Fatal("métrica fora da lista deveria dar erro")
	}
	q = flexQuery()
	q.GroupBy = []string{"s.company_id"}
	if _, _, err := buildFlexSQL(q, true); err == nil {
		t.Fatal("agrupamento fora da lista deveria dar erro")
	}
	q = flexQuery()
	q.Filters["company_id"] = "outra-empresa" // filtro desconhecido é ignorado
	sql, args, err := buildFlexSQL(q, true)
	if err != nil || strings.Contains(sql, "outra-empresa") || len(args) != 4 {
		t.Fatalf("filtro desconhecido deveria ser ignorado: %v %v", err, args)
	}
}

func TestFlexWhitelistsCoverDomain(t *testing.T) {
	for _, m := range domain.FlexMetrics {
		if _, ok := flexMetricSQL[m]; !ok {
			t.Errorf("métrica %s sem SQL", m)
		}
	}
	for _, d := range domain.FlexDimensions {
		if _, ok := flexDimensionSQL[d]; !ok {
			t.Errorf("dimensão %s sem SQL", d)
		}
	}
	for _, f := range domain.FlexFilters {
		if _, ok := flexFilterSQL[f]; !ok {
			t.Errorf("filtro %s sem SQL", f)
		}
	}
}
