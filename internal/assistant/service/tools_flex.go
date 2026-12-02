package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ProTrack-Solutions/protrack-api/internal/assistant/domain"
	reportsDomain "github.com/ProTrack-Solutions/protrack-api/internal/reports/domain"
	"github.com/google/uuid"
)

// FlexSalesQuerier executa a consulta flexível de vendas
type FlexSalesQuerier interface {
	FlexSales(ctx context.Context, q domain.FlexQuery) ([]domain.FlexRow, domain.FlexRow, error)
}

const (
	defaultFlexLimit = 20
	flexQueryTimeout = 10 * time.Second
	maxFlexPeriodDay = 731
)

var flexMetricLabels = map[string]string{
	"faturamento": "Faturamento", "quantidade": "Quantidade vendida", "lucro": "Lucro bruto", "custo": "Custo",
	"margem": "Margem %", "vendas": "Nº de vendas", "ticket_medio": "Ticket médio", "desconto": "Descontos",
}

var flexDimensionLabels = map[string]string{
	"produto": "Produto", "modelo": "Modelo", "categoria": "Categoria", "vendedor": "Vendedor", "cliente": "Cliente",
	"forma_pagamento": "Forma de pagamento", "dia": "Dia", "semana": "Semana (início)", "mes": "Mês",
	"dia_semana": "Dia da semana", "hora": "Hora",
}

// Sinônimos que o modelo costuma usar
var flexMetricAliases = map[string]string{
	"receita": "faturamento", "vendido": "faturamento", "valor": "faturamento", "total": "faturamento", "faturado": "faturamento",
	"qtd": "quantidade", "unidades": "quantidade", "itens": "quantidade",
	"lucro_bruto": "lucro", "margem_percentual": "margem", "numero_vendas": "vendas", "qtd_vendas": "vendas",
	"ticket": "ticket_medio", "descontos": "desconto",
}

var flexDimensionAliases = map[string]string{
	"produtos": "produto", "categorias": "categoria", "vendedores": "vendedor", "clientes": "cliente",
	"pagamento": "forma_pagamento", "forma_de_pagamento": "forma_pagamento", "dias": "dia", "semanas": "semana",
	"meses": "mes", "mês": "mes", "dia_da_semana": "dia_semana", "weekday": "dia_semana", "horas": "hora", "horario": "hora",
}

// Formas de pagamento em português → valor do banco (payment_method_enum)
var paymentAliases = map[string]string{
	"dinheiro": "cash", "especie": "cash", "cash": "cash",
	"pix":     "pix",
	"credito": "credit_card", "cartao de credito": "credit_card", "cartao credito": "credit_card", "credit_card": "credit_card",
	"debito": "debit_card", "cartao de debito": "debit_card", "cartao debito": "debit_card", "debit_card": "debit_card",
	"transferencia": "bank_transfer", "ted": "bank_transfer", "bank_transfer": "bank_transfer",
	"a prazo": "installments", "prazo": "installments", "crediario": "installments", "parcelado": "installments", "installments": "installments",
	"vale-troca": "store_credit", "vale troca": "store_credit", "store_credit": "store_credit",
	"outros": "other", "other": "other",
}

func flexTools() []tool {
	enum := func(values []string) map[string]any {
		return map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": values}}
	}
	metrics := enum(domain.FlexMetrics)
	metrics["description"] = "O que medir (uma ou mais). Padrão: faturamento."
	groups := enum(domain.FlexDimensions)
	groups["description"] = "Como agrupar (até 2, ex.: [\"categoria\", \"mes\"]). hora = horário do dia em que a venda foi feita (09h, 10h...); dia_semana = segunda a domingo. Vazio = só o total."

	return []tool{
		newTool(
			"consulta_vendas",
			"Consulta FLEXÍVEL de vendas: monte a pergunta escolhendo o que medir, como agrupar e filtrar. "+
				"Use quando nenhuma análise pronta responder, ex.: 'vendas por categoria mês a mês', 'quanto o Marcos vendeu em Pix', "+
				"'top 10 produtos de sábado', 'ticket médio por vendedor', 'que horas vendo mais', 'quanto vendi de roupas em outubro'. "+
				"Valores calculados pelos itens vendidos (sem canceladas). "+
				"IMPORTANTE: se a pergunta citar um vendedor, cliente, produto ou categoria, coloque o nome no filtro correspondente "+
				"(ou agrupe por esse campo); sem isso o total é de TODOS. Confira o campo 'escopo' do resultado antes de responder.",
			map[string]any{
				"metricas":          metrics,
				"agrupar_por":       groups,
				"data_inicio":       map[string]any{"type": "string", "description": "AAAA-MM-DD (inclusiva). Omitir = primeiro dia do mês atual."},
				"data_fim":          map[string]any{"type": "string", "description": "AAAA-MM-DD (inclusiva). Omitir = hoje."},
				"filtro_produto":    map[string]any{"type": "string", "description": "Parte do nome do produto ou código de barras."},
				"filtro_categoria":  map[string]any{"type": "string", "description": "Parte do nome da categoria."},
				"filtro_vendedor":   map[string]any{"type": "string", "description": "Parte do nome do vendedor."},
				"filtro_cliente":    map[string]any{"type": "string", "description": "Parte do nome do cliente."},
				"filtro_pagamento":  map[string]any{"type": "string", "description": "pix, dinheiro, credito, debito, transferencia, a prazo ou vale-troca."},
				"filtro_dia_semana": map[string]any{"type": "string", "description": "Só um dia da semana: segunda, terça, ..., domingo."},
				"ordenar_por":       map[string]any{"type": "string", "description": "Métrica ou agrupamento para ordenar. Padrão: tempo em ordem cronológica, senão a primeira métrica."},
				"ordem":             map[string]any{"type": "string", "enum": []string{"desc", "asc"}, "description": "desc = maiores primeiro (padrão), asc = menores primeiro."},
				"limite":            map[string]any{"type": "integer", "description": fmt.Sprintf("Máximo de linhas (padrão %d, máx. %d), ex.: 10 para 'top 10'.", defaultFlexLimit, domain.FlexMaxLimit)},
			},
			(*Service).toolFlexSales,
		),
	}
}

func (s *Service) toolFlexSales(ctx context.Context, companyID uuid.UUID, args toolArgs) (any, error) {
	if s.flex == nil {
		return nil, fmt.Errorf("consulta flexível indisponível")
	}
	q, err := s.parseFlexArgs(ctx, companyID, args)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, flexQueryTimeout)
	defer cancel()
	rows, total, err := s.flex.FlexSales(ctx, q)
	if err != nil {
		return nil, err
	}
	return flexResult(q, rows, total), nil
}

func (s *Service) parseFlexArgs(ctx context.Context, companyID uuid.UUID, args toolArgs) (domain.FlexQuery, error) {
	_, now, err := s.reports.CompanyClock(ctx, companyID)
	if err != nil {
		return domain.FlexQuery{}, err
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	q := domain.FlexQuery{
		CompanyID: companyID,
		TZ:        now.Location().String(),
		Start:     time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC),
		Filters:   map[string]string{},
		Limit:     clamp(args.int("limite", defaultFlexLimit), 1, domain.FlexMaxLimit),
		Asc:       strings.EqualFold(args.str("ordem"), "asc"),
	}
	end := today
	if v := args.str("data_inicio"); v != "" {
		if q.Start, err = parseFlexibleDate(v, false); err != nil {
			return q, fmt.Errorf("%w: data_inicio deve estar no formato AAAA-MM-DD", reportsDomain.ErrInvalidReportParams)
		}
	}
	if v := args.str("data_fim"); v != "" {
		if end, err = parseFlexibleDate(v, true); err != nil {
			return q, fmt.Errorf("%w: data_fim deve estar no formato AAAA-MM-DD", reportsDomain.ErrInvalidReportParams)
		}
	}
	if end.Before(q.Start) {
		return q, fmt.Errorf("%w: a data final não pode ser anterior à inicial", reportsDomain.ErrInvalidReportParams)
	}
	if days := int(end.Sub(q.Start).Hours()/24) + 1; days > maxFlexPeriodDay {
		return q, fmt.Errorf("%w: o período máximo é de %d dias", reportsDomain.ErrInvalidReportParams, maxFlexPeriodDay)
	}
	q.End = end.AddDate(0, 0, 1)

	for _, m := range args.list("metricas") {
		m = normalizeKey(m, flexMetricAliases)
		if !domain.FlexContains(domain.FlexMetrics, m) {
			return q, fmt.Errorf("%w: métrica %q não existe (use %s)", reportsDomain.ErrInvalidReportParams, m, strings.Join(domain.FlexMetrics, ", "))
		}
		if !domain.FlexContains(q.Metrics, m) {
			q.Metrics = append(q.Metrics, m)
		}
	}
	if len(q.Metrics) == 0 {
		q.Metrics = []string{"faturamento"}
	}

	for _, d := range args.list("agrupar_por") {
		d = normalizeKey(d, flexDimensionAliases)
		if !domain.FlexContains(domain.FlexDimensions, d) {
			return q, fmt.Errorf("%w: agrupamento %q não existe (use %s)", reportsDomain.ErrInvalidReportParams, d, strings.Join(domain.FlexDimensions, ", "))
		}
		if !domain.FlexContains(q.GroupBy, d) {
			q.GroupBy = append(q.GroupBy, d)
		}
	}
	if len(q.GroupBy) > domain.FlexMaxGroupBy {
		return q, fmt.Errorf("%w: agrupe por no máximo %d campos", reportsDomain.ErrInvalidReportParams, domain.FlexMaxGroupBy)
	}

	for _, f := range []string{"produto", "categoria", "vendedor", "cliente"} {
		if v := args.str("filtro_" + f); v != "" {
			q.Filters[f] = v
		}
	}
	if v := args.str("filtro_pagamento"); v != "" {
		method, ok := paymentAliases[fold(strings.TrimSpace(v))]
		if !ok {
			return q, fmt.Errorf("%w: forma de pagamento %q não reconhecida", reportsDomain.ErrInvalidReportParams, v)
		}
		q.Filters["forma_pagamento"] = method
	}
	if v := args.str("filtro_dia_semana"); v != "" {
		dow, ok := isoWeekday(v)
		if !ok {
			return q, fmt.Errorf("%w: dia da semana %q não reconhecido", reportsDomain.ErrInvalidReportParams, v)
		}
		// Filtro por dia da semana = só aquele grupo de dia_semana
		q.Filters["dia_semana"] = dow
	}

	if v := args.str("ordenar_por"); v != "" {
		if m := normalizeKey(v, flexMetricAliases); domain.FlexContains(q.Metrics, m) {
			q.OrderBy = m
		} else if d := normalizeKey(v, flexDimensionAliases); domain.FlexContains(q.GroupBy, d) {
			q.OrderBy = d
		}
	}
	return q, nil
}

// flexResult tabela enxuta para a IA, com rótulos em português
func flexResult(q domain.FlexQuery, rows []domain.FlexRow, total domain.FlexRow) map[string]any {
	columns := make([]string, 0, len(q.GroupBy)+len(q.Metrics))
	for _, d := range q.GroupBy {
		columns = append(columns, flexDimensionLabels[d])
	}
	for _, m := range q.Metrics {
		columns = append(columns, flexMetricLabels[m])
	}

	lines := make([][]any, 0, len(rows))
	for _, r := range rows {
		line := make([]any, 0, len(columns))
		for i, g := range r.Groups {
			line = append(line, flexGroupLabel(q.GroupBy[i], g))
		}
		for _, v := range r.Values {
			line = append(line, round2(v))
		}
		lines = append(lines, line)
	}

	totals := map[string]any{}
	for i, m := range q.Metrics {
		if i < len(total.Values) {
			totals[flexMetricLabels[m]] = round2(total.Values[i])
		}
	}

	filters := map[string]string{}
	for k, v := range q.Filters {
		filters[k] = v
	}
	out := map[string]any{
		"periodo":     map[string]string{"inicio": q.Start.Format(dateLayout), "fim": q.End.AddDate(0, 0, -1).Format(dateLayout)},
		"escopo":      flexScope(q),
		"filtros":     filters,
		"colunas":     columns,
		"linhas":      lines,
		"total_geral": totals,
		"observacao":  "Valores pelos itens vendidos, sem vendas canceladas. Margem e ticket médio já calculados.",
	}
	if len(q.GroupBy) > 0 && len(rows) >= q.Limit {
		out["aviso"] = fmt.Sprintf("Mostrando as primeiras %d linhas; o total geral considera tudo.", q.Limit)
	}
	if len(q.GroupBy) > 0 && len(rows) == 0 {
		out["aviso"] = "Nenhuma venda encontrada com esses filtros no período."
	}
	return out
}

var isoWeekdayNames = map[string]string{
	"1": "segunda", "2": "terça", "3": "quarta", "4": "quinta", "5": "sexta", "6": "sábado", "7": "domingo",
}

func flexGroupLabel(dimension, value string) string {
	switch dimension {
	case "forma_pagamento":
		return label(paymentLabels, value)
	case "dia_semana":
		if n, ok := isoWeekdayNames[value]; ok {
			return n
		}
	case "hora":
		return value + "h"
	}
	return value
}

var paymentLabels = map[string]string{
	"cash": "Dinheiro", "credit_card": "Cartão de crédito", "debit_card": "Cartão de débito", "pix": "Pix",
	"bank_transfer": "Transferência", "installments": "A prazo", "other": "Outros", "store_credit": "Vale-troca",
}

func label(labels map[string]string, v string) string {
	if l, ok := labels[v]; ok {
		return l
	}
	return v
}

func isoWeekday(v string) (string, bool) {
	v = fold(strings.TrimSpace(v))
	v = strings.TrimSuffix(v, "-feira")
	v = strings.TrimSuffix(v, " feira")
	for num, name := range isoWeekdayNames {
		if fold(name) == v || num == v {
			return num, true
		}
	}
	return "", false
}

func normalizeKey(v string, aliases map[string]string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	v = strings.ReplaceAll(v, " ", "_")
	if a, ok := aliases[v]; ok {
		return a
	}
	return v
}

// fold tira acentos e maiúsculas ("Cartão de Crédito" → "cartao de credito")
func fold(s string) string {
	r := strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "é", "e", "ê", "e", "í", "i",
		"ó", "o", "ô", "o", "õ", "o", "ú", "u", "ç", "c")
	return r.Replace(strings.ToLower(s))
}

// parseFlexibleDate aceita os formatos que o modelo costuma mandar:
// "2026-11-05", "05/11/2026" e "2026-11" (mês inteiro: dia 1 no início ou o
// último dia do mês quando endOfMonth=true).
func parseFlexibleDate(v string, endOfMonth bool) (time.Time, error) {
	v = strings.TrimSpace(v)
	if t, err := time.Parse(dateLayout, v); err == nil {
		return t, nil
	}
	if t, err := time.Parse("02/01/2006", v); err == nil {
		return t, nil
	}
	if t, err := time.Parse("2006-01", v); err == nil {
		if endOfMonth {
			return t.AddDate(0, 1, -1), nil
		}
		return t, nil
	}
	return time.Time{}, fmt.Errorf("data inválida: %q", v)
}

// flexScope descreve em português o que entrou na conta, dizendo também o
// que NÃO foi filtrado. Evita a IA atribuir a uma pessoa um total que é de
// todo mundo (ex.: pergunta sobre o Marcos, consulta sem filtro de vendedor).
func flexScope(q domain.FlexQuery) string {
	parts := []struct{ key, all, one string }{
		{"vendedor", "TODOS os vendedores", "vendedor contendo %q"},
		{"cliente", "TODOS os clientes", "cliente contendo %q"},
		{"produto", "TODOS os produtos", "produto contendo %q"},
		{"categoria", "TODAS as categorias", "categoria contendo %q"},
		{"forma_pagamento", "TODAS as formas de pagamento", "pagamento %s"},
		{"dia_semana", "TODOS os dias da semana", "só %s"},
	}
	grouped := map[string]bool{}
	for _, d := range q.GroupBy {
		grouped[d] = true
	}
	var out []string
	for _, p := range parts {
		v, filtered := q.Filters[p.key]
		switch {
		case filtered && p.key == "forma_pagamento":
			out = append(out, fmt.Sprintf(p.one, label(paymentLabels, v)))
		case filtered && p.key == "dia_semana":
			out = append(out, fmt.Sprintf(p.one, isoWeekdayNames[v]))
		case filtered:
			out = append(out, fmt.Sprintf(p.one, v))
		case grouped[p.key]:
			out = append(out, "separado por "+flexDimensionLabels[p.key])
		default:
			out = append(out, p.all)
		}
	}
	return strings.Join(out, " · ")
}
