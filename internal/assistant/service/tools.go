package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ProTrack-Solutions/protrack-api/internal/assistant/llm"
	reportsDomain "github.com/ProTrack-Solutions/protrack-api/internal/reports/domain"
	"github.com/google/uuid"
)

const (
	dateLayout         = "2006-01-02"
	defaultReportRows  = 20
	maxReportRows      = 50
	defaultLowStock    = 5
	maxLowStockResults = 100
)

// tool ferramenta exposta para a IA. O companyID vem SEMPRE do JWT: a IA não
// tem como escolher (nem ver) de qual empresa são os dados.
type tool struct {
	def llm.Tool
	run func(s *Service, ctx context.Context, companyID uuid.UUID, args toolArgs) (any, error)
}

func newTool(name, description string, properties map[string]any, run func(s *Service, ctx context.Context, companyID uuid.UUID, args toolArgs) (any, error)) tool {
	if properties == nil {
		properties = map[string]any{}
	}
	return tool{
		def: llm.Tool{
			Type: "function",
			Function: llm.ToolFunction{
				Name:        name,
				Description: description,
				Parameters:  map[string]any{"type": "object", "properties": properties},
			},
		},
		run: run,
	}
}

var reportDescriptions = []struct {
	t    reportsDomain.ReportType
	desc string
}{
	{reportsDomain.ReportSales, "lista de vendas do período com faturamento, ticket médio, descontos e canceladas"},
	{reportsDomain.ReportSalesByDay, "faturamento e lucro bruto dia a dia"},
	{reportsDomain.ReportSalesByPaymentMethod, "vendas por forma de pagamento (pix, cartão, dinheiro...)"},
	{reportsDomain.ReportSalesBySeller, "vendas por vendedor"},
	{reportsDomain.ReportSalesByCustomer, "vendas por cliente (melhores clientes)"},
	{reportsDomain.ReportProductsABC, "curva ABC: produtos que mais faturam"},
	{reportsDomain.ReportProfitCategory, "lucro e margem por categoria de produto"},
	{reportsDomain.ReportInventory, "posição atual do estoque e valor a custo/venda (não usa período)"},
	{reportsDomain.ReportStockMovements, "movimentações de estoque (entradas, vendas, ajustes)"},
	{reportsDomain.ReportDRE, "DRE: receita, custos, despesas e resultado"},
	{reportsDomain.ReportPaymentsReceived, "pagamentos recebidos de clientes: quanto recebi, entradas do crediário e de parcelas"},
	{reportsDomain.ReportOpenInstallments, "parcelas a receber em aberto / vencidas (inadimplência)"},
	{reportsDomain.ReportBillsPayable, "contas a pagar"},
	{reportsDomain.ReportCashSessions, "aberturas e fechamentos de caixa"},
}

func buildTools() []tool {
	types := make([]string, 0, len(reportDescriptions))
	var lines []string
	for _, r := range reportDescriptions {
		types = append(types, string(r.t))
		lines = append(lines, fmt.Sprintf("- %s: %s", r.t, r.desc))
	}

	period := map[string]any{
		"data_inicio": map[string]any{"type": "string", "description": "Data inicial AAAA-MM-DD (inclusiva). Omitir = primeiro dia do mês atual."},
		"data_fim":    map[string]any{"type": "string", "description": "Data final AAAA-MM-DD (inclusiva). Omitir = hoje."},
	}

	reportProps := map[string]any{
		"tipo":       map[string]any{"type": "string", "enum": types, "description": "Qual relatório consultar."},
		"max_linhas": map[string]any{"type": "integer", "description": fmt.Sprintf("Quantas linhas do detalhe trazer (padrão %d, máx. %d). Os indicadores e totais sempre vêm completos.", defaultReportRows, maxReportRows)},
	}
	for k, v := range period {
		reportProps[k] = v
	}

	return append([]tool{
		newTool(
			"consultar_relatorio",
			"Consulta um relatório gerencial da empresa e devolve indicadores, totais e as primeiras linhas. Relatórios disponíveis:\n"+strings.Join(lines, "\n"),
			reportProps,
			(*Service).toolReport,
		),
		newTool(
			"produtos_estoque_baixo",
			"Lista os produtos com estoque abaixo do limite de estoque baixo configurado pela empresa (ou zerados). Não precisa de parâmetros.",
			nil,
			(*Service).toolLowStock,
		),
		newTool(
			"projecao_vendas",
			"Projeta o faturamento com base no histórico diário de vendas (média recente ajustada pelo dia da semana). "+
				"SEMPRE devolve o realizado no mês atual e a projeção de fechamento do mês (use para 'este mês', 'como vai fechar o mês'). "+
				"Também traz melhor e pior dia da semana.",
			map[string]any{
				"dias": map[string]any{"type": "integer", "description": "Use SOMENTE se o usuário pedir explicitamente os próximos N dias (1 a 90). Para perguntas sobre o mês, NÃO informe."},
			},
			(*Service).toolForecast,
		),
	}, append(append(append(businessTools(), catalogTools()...), flexTools()...), calcTools()...)...)
}

// ---------- consultar_relatorio ----------

func (s *Service) toolReport(ctx context.Context, companyID uuid.UUID, args toolArgs) (any, error) {
	t := reportsDomain.ReportType(args.str("tipo"))
	if t == "" {
		return nil, fmt.Errorf("informe o parâmetro 'tipo'")
	}
	maxRows := clamp(args.int("max_linhas", defaultReportRows), 1, maxReportRows)

	report, err := s.reports.GenerateReport(ctx, companyID, reportsDomain.ReportRequest{
		Type:      t,
		StartDate: args.str("data_inicio"),
		EndDate:   args.str("data_fim"),
	})
	if err != nil {
		return nil, err
	}
	return compactReport(report, maxRows), nil
}

// compactReport transforma o relatório num formato enxuto para a IA: nomes
// das colunas uma vez, linhas como listas na mesma ordem, datas como texto e
// no máximo maxRows linhas.
func compactReport(r reportsDomain.Report, maxRows int) map[string]any {
	indicators := make(map[string]any, len(r.Summary))
	for _, s := range r.Summary {
		indicators[s.Label] = formatSummary(s)
	}

	out := map[string]any{
		"titulo":       r.Title,
		"descricao":    r.Description,
		"indicadores":  indicators,
		"total_linhas": len(r.Rows),
	}
	if r.UsesPeriod {
		out["periodo"] = map[string]string{"inicio": r.StartDate, "fim": r.EndDate}
	}

	if len(r.Totals) == len(r.Columns) {
		totals := map[string]any{}
		for i, v := range r.Totals {
			if v != nil && i > 0 {
				totals[r.Columns[i].Label] = plainValue(v)
			}
		}
		if len(totals) > 0 {
			out["totais"] = totals
		}
	}

	// Colunas uma vez e linhas como listas: bem menos tokens do que repetir o
	// nome de cada coluna em todas as linhas (o modelo lê o prompt devagar)
	columns := make([]string, len(r.Columns))
	for i, c := range r.Columns {
		columns[i] = c.Label
	}
	out["colunas"] = columns

	n := min(len(r.Rows), maxRows)
	rows := make([][]any, 0, n)
	for _, row := range r.Rows[:n] {
		values := make([]any, len(row))
		for i, v := range row {
			values[i] = plainValue(v)
		}
		rows = append(rows, values)
	}
	out["linhas"] = rows
	if len(r.Rows) > n {
		out["aviso"] = fmt.Sprintf("Mostrando %d de %d linhas. Use indicadores/totais para valores do período inteiro.", n, len(r.Rows))
	}
	if len(r.Notes) > 0 {
		out["observacoes"] = r.Notes
	}
	return out
}

func formatSummary(s reportsDomain.SummaryItem) any {
	if s.Type == reportsDomain.ColumnPercent {
		return fmt.Sprintf("%.2f%%", s.Value)
	}
	return round2(s.Value)
}

func plainValue(v any) any {
	switch x := v.(type) {
	case time.Time:
		if x.Hour() == 0 && x.Minute() == 0 && x.Second() == 0 {
			return x.Format(dateLayout)
		}
		return x.Format("2006-01-02 15:04")
	case float64:
		return round2(x)
	default:
		return v
	}
}

// ---------- produtos_estoque_baixo ----------

type lowStockItem struct {
	Produto   string `json:"produto"`
	Categoria string `json:"categoria"`
	Saldo     int64  `json:"saldo"`
}

func (s *Service) toolLowStock(ctx context.Context, companyID uuid.UUID, _ toolArgs) (any, error) {
	report, err := s.reports.GenerateReport(ctx, companyID, reportsDomain.ReportRequest{Type: reportsDomain.ReportInventory})
	if err != nil {
		return nil, err
	}
	threshold := s.lowStockThreshold(ctx, companyID)

	iProduct := columnIndex(report, "product")
	iCategory := columnIndex(report, "category")
	iQty := columnIndex(report, "quantity")
	if iProduct < 0 || iQty < 0 {
		return nil, fmt.Errorf("relatório de estoque sem as colunas esperadas")
	}

	var items []lowStockItem
	zeroed := 0
	for _, row := range report.Rows {
		qty, ok := toInt(row[iQty]) // produtos a granel vêm como texto e ficam de fora
		if !ok || float64(qty) >= threshold {
			continue
		}
		if qty <= 0 {
			zeroed++
		}
		item := lowStockItem{Produto: fmt.Sprint(row[iProduct]), Saldo: qty}
		if iCategory >= 0 {
			item.Categoria = fmt.Sprint(row[iCategory])
		}
		items = append(items, item)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Saldo < items[j].Saldo })

	total := len(items)
	out := map[string]any{
		"limite_estoque_baixo": threshold,
		"regra":                fmt.Sprintf("saldo estritamente menor que %v unidades (produtos a granel não entram)", threshold),
		"total_produtos":       total,
		"zerados_ou_negativos": zeroed,
	}
	if total > maxLowStockResults {
		items = items[:maxLowStockResults]
		out["aviso"] = fmt.Sprintf("Mostrando os %d com menor saldo de %d.", maxLowStockResults, total)
	}
	if items == nil {
		items = []lowStockItem{}
	}
	out["produtos"] = items
	return out, nil
}

func (s *Service) lowStockThreshold(ctx context.Context, companyID uuid.UUID) float64 {
	if s.settings == nil {
		return defaultLowStock
	}
	v, err := s.settings.LowStockThreshold(ctx, companyID)
	if err != nil || v <= 0 {
		return defaultLowStock
	}
	return v
}

// ---------- helpers ----------

func columnIndex(r reportsDomain.Report, key string) int {
	for i, c := range r.Columns {
		if c.Key == key {
			return i
		}
	}
	return -1
}

func toInt(v any) (int64, bool) {
	switch x := v.(type) {
	case int:
		return int64(x), true
	case int32:
		return int64(x), true
	case int64:
		return x, true
	case float64:
		return int64(x), true
	default:
		return 0, false
	}
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	default:
		return 0, false
	}
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func clamp(v, lo, hi int) int { return max(lo, min(v, hi)) }

// toolArgs argumentos que a IA mandou. Tudo é tolerante: valor ausente ou com
// tipo errado vira o padrão.
type toolArgs map[string]any

func parseArgs(raw json.RawMessage) toolArgs {
	args := toolArgs{}
	if len(raw) == 0 {
		return args
	}
	if err := json.Unmarshal(raw, &args); err == nil {
		return args
	}
	// Alguns modelos mandam os argumentos como string JSON
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		_ = json.Unmarshal([]byte(s), &args)
	}
	return args
}

func (a toolArgs) str(key string) string {
	if v, ok := a[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func (a toolArgs) int(key string, def int) int {
	switch v := a[key].(type) {
	case float64:
		return int(v)
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return n
		}
	}
	return def
}

func isReportType(name string) bool {
	for _, r := range reportDescriptions {
		if string(r.t) == name {
			return true
		}
	}
	return false
}

// aliasToReport transforma uma chamada "cash_sessions({...})" em
// "consultar_relatorio({tipo: cash_sessions, ...})", mantendo datas e limites
func aliasToReport(call llm.ToolCall) llm.ToolCall {
	args := parseArgs(call.Function.Arguments)
	args["tipo"] = call.Function.Name
	raw, err := json.Marshal(args)
	if err != nil {
		raw = []byte(fmt.Sprintf(`{"tipo":%q}`, call.Function.Name))
	}
	call.Function = llm.ToolCallFunction{Name: "consultar_relatorio", Arguments: raw}
	return call
}

// list aceita lista JSON (["a","b"]) ou texto separado por vírgula ("a, b")
func (a toolArgs) list(key string) []string {
	var out []string
	switch v := a[key].(type) {
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
	case string:
		for _, part := range strings.Split(v, ",") {
			if p := strings.TrimSpace(part); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}
