package repository

import (
	"context"
	"fmt"
	"strings"

	pgconv "github.com/ProTrack-Solutions/protrack-api/internal/adapters/pgtype"
	"github.com/ProTrack-Solutions/protrack-api/internal/assistant/domain"
)

// SQL dinâmico da consulta flexível. Cada identificador sai destes mapas
// fechados; valores vão sempre como parâmetros ($n). $1 = empresa, $2 = fuso,
// $3/$4 = período [início, fim).

const flexFaturamento = "SUM(si.quantity * si.unit_price - COALESCE(si.discount, 0))"
const flexCusto = "SUM(si.quantity * COALESCE(si.unit_cost, p.cost_price))"

var flexMetricSQL = map[string]string{
	"faturamento":  flexFaturamento,
	"quantidade":   "SUM(si.quantity)",
	"custo":        flexCusto,
	"lucro":        "(" + flexFaturamento + " - " + flexCusto + ")",
	"margem":       "CASE WHEN " + flexFaturamento + " = 0 THEN 0 ELSE (" + flexFaturamento + " - " + flexCusto + ") / " + flexFaturamento + " * 100 END",
	"vendas":       "COUNT(DISTINCT s.id)",
	"ticket_medio": flexFaturamento + " / NULLIF(COUNT(DISTINCT s.id), 0)",
	"desconto":     "SUM(COALESCE(si.discount, 0))",
}

var flexDimensionSQL = map[string]string{
	"produto":         "p.name",
	"modelo":          "COALESCE(p.model_name, p.name)",
	"categoria":       "COALESCE(pc.name, 'Sem categoria')",
	"vendedor":        "COALESCE(u.name, 'Sem vendedor')",
	"cliente":         "COALESCE(c.full_name, 'Consumidor final')",
	"forma_pagamento": "COALESCE(s.payment_method::TEXT, 'other')",
	"dia":             "to_char(s.sale_at AT TIME ZONE $2::text, 'YYYY-MM-DD')",
	"semana":          "to_char(date_trunc('week', s.sale_at AT TIME ZONE $2::text), 'YYYY-MM-DD')",
	"mes":             "to_char(s.sale_at AT TIME ZONE $2::text, 'YYYY-MM')",
	"dia_semana":      "EXTRACT(ISODOW FROM s.sale_at AT TIME ZONE $2::text)::INT::TEXT",
	"hora":            "LPAD(EXTRACT(HOUR FROM s.sale_at AT TIME ZONE $2::text)::INT::TEXT, 2, '0')",
}

// %[1]s é o placeholder do parâmetro (pode aparecer mais de uma vez)
var flexFilterSQL = map[string]string{
	"produto":         "(p.name ILIKE '%%' || %[1]s || '%%' OR p.model_name ILIKE '%%' || %[1]s || '%%' OR p.barcode = %[1]s)",
	"categoria":       "pc.name ILIKE '%%' || %[1]s || '%%'",
	"vendedor":        "u.name ILIKE '%%' || %[1]s || '%%'",
	"cliente":         "c.full_name ILIKE '%%' || %[1]s || '%%'",
	"forma_pagamento": "s.payment_method::TEXT = %[1]s",
	"dia_semana":      "EXTRACT(ISODOW FROM s.sale_at AT TIME ZONE $2::text)::INT::TEXT = %[1]s",
}

// buildFlexSQL monta a consulta. grouped=false gera só o total geral (mesmos
// filtros, sem GROUP BY), usado para mostrar o total além das linhas.
func buildFlexSQL(q domain.FlexQuery, grouped bool) (string, []any, error) {
	if len(q.Metrics) == 0 {
		return "", nil, fmt.Errorf("nenhuma métrica")
	}
	args := []any{
		pgconv.ParseUUIDToPgType(q.CompanyID),
		q.TZ,
		q.Start.Format("2006-01-02"),
		q.End.Format("2006-01-02"),
	}

	var selects []string
	dims := 0
	if grouped {
		for i, d := range q.GroupBy {
			expr, ok := flexDimensionSQL[d]
			if !ok {
				return "", nil, fmt.Errorf("agrupamento desconhecido: %s", d)
			}
			selects = append(selects, fmt.Sprintf("(%s)::TEXT AS g%d", expr, i))
			dims++
		}
	}
	for i, m := range q.Metrics {
		expr, ok := flexMetricSQL[m]
		if !ok {
			return "", nil, fmt.Errorf("métrica desconhecida: %s", m)
		}
		selects = append(selects, fmt.Sprintf("COALESCE((%s)::FLOAT8, 0) AS m%d", expr, i))
	}

	where := []string{
		"s.company_id = $1",
		"s.deleted_at IS NULL",
		"s.status <> 'canceled'",
		"s.sale_at >= ($3::date)::timestamp AT TIME ZONE $2::text",
		"s.sale_at < ($4::date)::timestamp AT TIME ZONE $2::text",
	}
	// Ordem fixa dos filtros: o SQL gerado é determinístico (bom para teste e cache)
	for _, f := range domain.FlexFilters {
		v, ok := q.Filters[f]
		if !ok || strings.TrimSpace(v) == "" {
			continue
		}
		args = append(args, strings.TrimSpace(v))
		where = append(where, fmt.Sprintf(flexFilterSQL[f], fmt.Sprintf("$%d", len(args))))
	}

	var b strings.Builder
	b.WriteString("SELECT ")
	b.WriteString(strings.Join(selects, ", "))
	b.WriteString(`
FROM sale_items si
    INNER JOIN sales s ON s.id = si.sale_id
    INNER JOIN products p ON p.id = si.product_id
    LEFT JOIN product_categories pc ON pc.id = p.category_id
    LEFT JOIN users u ON u.id = s.created_by
    LEFT JOIN customers c ON c.id = s.customer_id
WHERE `)
	b.WriteString(strings.Join(where, "\n    AND "))

	if dims > 0 {
		groups := make([]string, dims)
		for i := range groups {
			groups[i] = fmt.Sprintf("%d", i+1)
		}
		b.WriteString("\nGROUP BY " + strings.Join(groups, ", "))
		b.WriteString("\nORDER BY " + flexOrder(q))
		limit := q.Limit
		if limit <= 0 || limit > domain.FlexMaxLimit {
			limit = domain.FlexMaxLimit
		}
		b.WriteString(fmt.Sprintf("\nLIMIT %d", limit))
	}
	return b.String(), args, nil
}

// flexOrder: pela coluna pedida; sem pedido, tempo em ordem cronológica e o
// resto pela primeira métrica, do maior para o menor
func flexOrder(q domain.FlexQuery) string {
	dir := "DESC"
	if q.Asc {
		dir = "ASC"
	}
	for i, m := range q.Metrics {
		if m == q.OrderBy {
			return fmt.Sprintf("m%d %s", i, dir)
		}
	}
	for i, d := range q.GroupBy {
		if d == q.OrderBy {
			return fmt.Sprintf("g%d %s", i, dir)
		}
	}
	if len(q.GroupBy) > 0 && domain.FlexTimeDimensions[q.GroupBy[0]] {
		if q.GroupBy[0] == "dia_semana" || q.GroupBy[0] == "hora" {
			return "g0::INT ASC" // "10" depois de "9"
		}
		return "g0 ASC"
	}
	return "m0 DESC"
}

// FlexSales executa a consulta flexível. Devolve as linhas agrupadas e a linha
// de total geral (mesmos filtros, sem agrupamento).
func (r *Repository) FlexSales(ctx context.Context, q domain.FlexQuery) ([]domain.FlexRow, domain.FlexRow, error) {
	var rows []domain.FlexRow
	if len(q.GroupBy) > 0 {
		sql, args, err := buildFlexSQL(q, true)
		if err != nil {
			return nil, domain.FlexRow{}, err
		}
		rows, err = r.scanFlex(ctx, sql, args, len(q.GroupBy), len(q.Metrics))
		if err != nil {
			return nil, domain.FlexRow{}, err
		}
	}

	sql, args, err := buildFlexSQL(q, false)
	if err != nil {
		return nil, domain.FlexRow{}, err
	}
	totals, err := r.scanFlex(ctx, sql, args, 0, len(q.Metrics))
	if err != nil {
		return nil, domain.FlexRow{}, err
	}
	var total domain.FlexRow
	if len(totals) > 0 {
		total = totals[0]
	}
	return rows, total, nil
}

func (r *Repository) scanFlex(ctx context.Context, sql string, args []any, dims, metrics int) ([]domain.FlexRow, error) {
	result, err := r.db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer result.Close()

	var out []domain.FlexRow
	for result.Next() {
		row := domain.FlexRow{Groups: make([]string, dims), Values: make([]float64, metrics)}
		dest := make([]any, 0, dims+metrics)
		for i := range row.Groups {
			dest = append(dest, &row.Groups[i])
		}
		for i := range row.Values {
			dest = append(dest, &row.Values[i])
		}
		if err := result.Scan(dest...); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, result.Err()
}
