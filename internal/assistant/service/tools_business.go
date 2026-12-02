package service

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	reportsDomain "github.com/ProTrack-Solutions/protrack-api/internal/reports/domain"
	"github.com/google/uuid"
)

// Análises prontas para a IA: o backend cruza os relatórios e faz as contas,
// a IA só explica. Cada uma reaproveita reports.GenerateReport.

const (
	// Janela para pegar tudo que está vencido (limite da API de relatórios: 731 dias)
	overdueLookbackDays = 730
	purchaseSalesDays   = 60
	defaultCoverageDays = 30
	defaultAgendaDays   = 30
	maxListItems        = 20
)

func businessTools() []tool {
	return []tool{
		newTool(
			"resumo_negocio",
			"Visão geral rápida do negócio agora: faturamento de hoje, do mês até hoje comparado com o mesmo período do mês anterior, "+
				"produtos com estoque baixo, valores vencidos a receber e a pagar. Use para 'como está meu negócio?', 'resumo do dia'. "+
				"NÃO use para quanto foi recebido/pago num período: para isso use consultar_relatorio (payments_received ou bills_payable).",
			nil,
			(*Service).toolBusinessSummary,
		),
		newTool(
			"comparar_periodos",
			"Compara faturamento, número de vendas, ticket médio, descontos e lucro bruto entre dois períodos, com a variação percentual. "+
				"Sem parâmetros compara o mês atual até hoje com o MESMO intervalo de dias do mês anterior (comparação justa).",
			map[string]any{
				"periodo_atual_inicio":    map[string]any{"type": "string", "description": "AAAA-MM-DD"},
				"periodo_atual_fim":       map[string]any{"type": "string", "description": "AAAA-MM-DD"},
				"periodo_anterior_inicio": map[string]any{"type": "string", "description": "AAAA-MM-DD"},
				"periodo_anterior_fim":    map[string]any{"type": "string", "description": "AAAA-MM-DD"},
			},
			(*Service).toolComparePeriods,
		),
		newTool(
			"inadimplencia_clientes",
			"Clientes com parcelas do crediário vencidas e não pagas, agrupados por cliente e ordenados pelo valor devido: total vencido, "+
				"quantidade de parcelas, maior atraso e telefone. Use para 'quem está me devendo', 'quem cobrar primeiro'.",
			nil,
			(*Service).toolOverdueCustomers,
		),
		newTool(
			"sugestao_compra",
			fmt.Sprintf("Sugere o que comprar/repor: cruza o estoque atual com a média de vendas dos últimos %d dias e calcula quantos dias "+
				"o estoque dura e quanto comprar para cobrir o período desejado, com o custo estimado.", purchaseSalesDays),
			map[string]any{
				"dias_cobertura": map[string]any{"type": "integer", "description": fmt.Sprintf("Para quantos dias de venda o estoque deve durar (padrão %d).", defaultCoverageDays)},
			},
			(*Service).toolPurchaseSuggestion,
		),
		newTool(
			"agenda_financeira",
			"Contas a pagar e parcelas a receber: o que já está vencido e o que vence nos próximos dias, com o saldo previsto (receber - pagar) "+
				"e a lista das próximas contas a pagar. Use para 'o que tenho para pagar', 'vou ter dinheiro para pagar as contas'.",
			map[string]any{
				"dias": map[string]any{"type": "integer", "description": fmt.Sprintf("Quantos dias à frente olhar (padrão %d, máx. 90).", defaultAgendaDays)},
			},
			(*Service).toolFinancialAgenda,
		),
	}
}

// companyToday data de hoje no calendário da empresa (meia-noite UTC)
func (s *Service) companyToday(ctx context.Context, companyID uuid.UUID) (time.Time, error) {
	_, now, err := s.reports.CompanyClock(ctx, companyID)
	if err != nil {
		return time.Time{}, err
	}
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC), nil
}

func (s *Service) report(ctx context.Context, companyID uuid.UUID, t reportsDomain.ReportType, start, end time.Time) (reportsDomain.Report, error) {
	req := reportsDomain.ReportRequest{Type: t}
	if !start.IsZero() {
		req.StartDate = start.Format(dateLayout)
		req.EndDate = end.Format(dateLayout)
	}
	return s.reports.GenerateReport(ctx, companyID, req)
}

// ---------- comparar_periodos ----------

type salesTotals struct {
	Inicio       string  `json:"inicio"`
	Fim          string  `json:"fim"`
	Faturamento  float64 `json:"faturamento"`
	Vendas       int     `json:"quantidade_de_vendas"`
	TicketMedio  float64 `json:"ticket_medio"`
	Descontos    float64 `json:"descontos"`
	LucroBruto   float64 `json:"lucro_bruto"`
	MargemBrutaP float64 `json:"margem_bruta_percentual"`
}

func (s *Service) salesTotals(ctx context.Context, companyID uuid.UUID, start, end time.Time) (salesTotals, error) {
	r, err := s.report(ctx, companyID, reportsDomain.ReportSalesByDay, start, end)
	if err != nil {
		return salesTotals{}, err
	}
	out := salesTotals{Inicio: start.Format(dateLayout), Fim: end.Format(dateLayout)}
	for _, row := range r.Rows {
		out.Faturamento += cell(r, row, "total")
		out.Vendas += int(cell(r, row, "sales"))
		out.Descontos += cell(r, row, "discount")
		out.LucroBruto += cell(r, row, "profit")
	}
	if out.Vendas > 0 {
		out.TicketMedio = round2(out.Faturamento / float64(out.Vendas))
	}
	if out.Faturamento > 0 {
		out.MargemBrutaP = round2(out.LucroBruto / out.Faturamento * 100)
	}
	out.Faturamento = round2(out.Faturamento)
	out.Descontos = round2(out.Descontos)
	out.LucroBruto = round2(out.LucroBruto)
	return out, nil
}

// cell valor numérico da coluna key na linha (0 se não existir)
func cell(r reportsDomain.Report, row []any, key string) float64 {
	i := columnIndex(r, key)
	if i < 0 || i >= len(row) {
		return 0
	}
	v, _ := toFloat(row[i])
	return v
}

func variation(current, previous float64) any {
	if previous == 0 {
		if current == 0 {
			return 0.0
		}
		return "sem base de comparação (período anterior zerado)"
	}
	return round2((current/previous - 1) * 100)
}

// samePeriodLastMonth do dia 1 até hoje no mês atual, e o mesmo intervalo no mês anterior
func samePeriodLastMonth(today time.Time) (time.Time, time.Time, time.Time, time.Time) {
	curStart := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	prevStart := curStart.AddDate(0, -1, 0)
	prevMonthEnd := curStart.AddDate(0, 0, -1)
	prevEnd := prevStart.AddDate(0, 0, today.Day()-1)
	if prevEnd.After(prevMonthEnd) {
		prevEnd = prevMonthEnd // ex.: 31/03 compara com 01/02..28/02
	}
	return curStart, today, prevStart, prevEnd
}

func (s *Service) toolComparePeriods(ctx context.Context, companyID uuid.UUID, args toolArgs) (any, error) {
	today, err := s.companyToday(ctx, companyID)
	if err != nil {
		return nil, err
	}
	curStart, curEnd, prevStart, prevEnd := samePeriodLastMonth(today)

	parse := func(key string, def time.Time) (time.Time, error) {
		v := args.str(key)
		if v == "" {
			return def, nil
		}
		t, err := time.Parse(dateLayout, v)
		if err != nil {
			return time.Time{}, fmt.Errorf("%w: %s deve estar no formato AAAA-MM-DD", reportsDomain.ErrInvalidReportParams, key)
		}
		return t, nil
	}
	if curStart, err = parse("periodo_atual_inicio", curStart); err != nil {
		return nil, err
	}
	if curEnd, err = parse("periodo_atual_fim", curEnd); err != nil {
		return nil, err
	}
	if prevStart, err = parse("periodo_anterior_inicio", prevStart); err != nil {
		return nil, err
	}
	if prevEnd, err = parse("periodo_anterior_fim", prevEnd); err != nil {
		return nil, err
	}

	cur, err := s.salesTotals(ctx, companyID, curStart, curEnd)
	if err != nil {
		return nil, err
	}
	prev, err := s.salesTotals(ctx, companyID, prevStart, prevEnd)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"periodo_atual":    cur,
		"periodo_anterior": prev,
		"variacao_percentual": map[string]any{
			"faturamento":          variation(cur.Faturamento, prev.Faturamento),
			"quantidade_de_vendas": variation(float64(cur.Vendas), float64(prev.Vendas)),
			"ticket_medio":         variation(cur.TicketMedio, prev.TicketMedio),
			"lucro_bruto":          variation(cur.LucroBruto, prev.LucroBruto),
		},
		"diferenca_faturamento": round2(cur.Faturamento - prev.Faturamento),
	}, nil
}

// ---------- inadimplencia_clientes ----------

type debtor struct {
	Cliente         string  `json:"cliente"`
	Telefone        string  `json:"telefone,omitempty"`
	TotalVencido    float64 `json:"total_vencido"`
	ParcelasVenc    int     `json:"parcelas_vencidas"`
	MaiorAtrasoDias int64   `json:"maior_atraso_dias"`
}

func (s *Service) toolOverdueCustomers(ctx context.Context, companyID uuid.UUID, _ toolArgs) (any, error) {
	today, err := s.companyToday(ctx, companyID)
	if err != nil {
		return nil, err
	}
	r, err := s.report(ctx, companyID, reportsDomain.ReportOpenInstallments, today.AddDate(0, 0, -overdueLookbackDays), today)
	if err != nil {
		return nil, err
	}
	iCustomer, iPhone, iDays := columnIndex(r, "customer"), columnIndex(r, "phone"), columnIndex(r, "days_overdue")
	if iCustomer < 0 || iDays < 0 {
		return nil, fmt.Errorf("relatório de parcelas sem as colunas esperadas")
	}

	byCustomer := map[string]*debtor{}
	var total float64
	for _, row := range r.Rows {
		days, _ := toInt(row[iDays])
		if days <= 0 {
			continue
		}
		name := fmt.Sprint(row[iCustomer])
		d, ok := byCustomer[name]
		if !ok {
			d = &debtor{Cliente: name}
			if iPhone >= 0 {
				d.Telefone = fmt.Sprint(row[iPhone])
			}
			byCustomer[name] = d
		}
		balance := cell(r, row, "balance")
		d.TotalVencido += balance
		d.ParcelasVenc++
		d.MaiorAtrasoDias = max(d.MaiorAtrasoDias, days)
		total += balance
	}

	list := make([]debtor, 0, len(byCustomer))
	for _, d := range byCustomer {
		d.TotalVencido = round2(d.TotalVencido)
		list = append(list, *d)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].TotalVencido > list[j].TotalVencido })

	out := map[string]any{
		"total_vencido":        round2(total),
		"clientes_devedores":   len(list),
		"criterio_ordenacao":   "maior valor vencido primeiro",
		"considera_vencimento": fmt.Sprintf("parcelas vencidas nos últimos %d dias", overdueLookbackDays),
	}
	if len(list) > maxListItems {
		out["aviso"] = fmt.Sprintf("Mostrando os %d maiores devedores de %d.", maxListItems, len(list))
		list = list[:maxListItems]
	}
	out["clientes"] = list
	return out, nil
}

// ---------- sugestao_compra ----------

type purchaseItem struct {
	Produto          string  `json:"produto"`
	Estoque          int64   `json:"estoque_atual"`
	VendidoNoPeriodo float64 `json:"vendido_ultimos_dias"`
	MediaDiaria      float64 `json:"media_vendida_por_dia"`
	DiasDeEstoque    any     `json:"dias_de_estoque"`
	SugestaoCompra   int64   `json:"sugestao_comprar"`
	CustoEstimado    float64 `json:"custo_estimado"`
}

func (s *Service) toolPurchaseSuggestion(ctx context.Context, companyID uuid.UUID, args toolArgs) (any, error) {
	coverage := clamp(args.int("dias_cobertura", defaultCoverageDays), 1, 180)
	today, err := s.companyToday(ctx, companyID)
	if err != nil {
		return nil, err
	}

	sales, err := s.report(ctx, companyID, reportsDomain.ReportProductsABC, today.AddDate(0, 0, -purchaseSalesDays), today.AddDate(0, 0, -1))
	if err != nil {
		return nil, err
	}
	inventory, err := s.report(ctx, companyID, reportsDomain.ReportInventory, time.Time{}, time.Time{})
	if err != nil {
		return nil, err
	}

	// Os relatórios não trazem o id do produto: o cruzamento é pelo nome
	// (variações com o mesmo nome são somadas)
	sold := map[string]float64{}
	iSoldProduct := columnIndex(sales, "product")
	for _, row := range sales.Rows {
		if iSoldProduct >= 0 {
			sold[normalizeName(fmt.Sprint(row[iSoldProduct]))] += cell(sales, row, "quantity")
		}
	}

	type stock struct {
		name     string
		qty      int64
		costSum  float64 // soma dos custos unitários das variações
		variants int
	}
	stocks := map[string]*stock{}
	iProduct, iQty := columnIndex(inventory, "product"), columnIndex(inventory, "quantity")
	if iProduct < 0 || iQty < 0 {
		return nil, fmt.Errorf("relatório de estoque sem as colunas esperadas")
	}
	for _, row := range inventory.Rows {
		qty, ok := toInt(row[iQty]) // granel não controla saldo
		if !ok {
			continue
		}
		name := fmt.Sprint(row[iProduct])
		key := normalizeName(name)
		st, ok := stocks[key]
		if !ok {
			st = &stock{name: name}
			stocks[key] = st
		}
		st.qty += qty
		st.costSum += cell(inventory, row, "cost_price")
		st.variants++
	}

	var items []purchaseItem
	var totalCost float64
	for key, st := range stocks {
		qtySold := sold[key]
		if qtySold <= 0 {
			continue // sem venda no período: não há giro para projetar
		}
		perDay := qtySold / purchaseSalesDays
		need := int64(math.Ceil(perDay*float64(coverage))) - st.qty
		if need <= 0 {
			continue
		}
		unitCost := st.costSum / float64(max(st.variants, 1)) // custo médio das variações
		item := purchaseItem{
			Produto:          st.name,
			Estoque:          st.qty,
			VendidoNoPeriodo: round2(qtySold),
			MediaDiaria:      round2(perDay),
			SugestaoCompra:   need,
			CustoEstimado:    round2(unitCost * float64(need)),
		}
		if st.qty <= 0 {
			item.DiasDeEstoque = "esgotado"
		} else {
			item.DiasDeEstoque = round2(float64(st.qty) / perDay)
		}
		totalCost += item.CustoEstimado
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool {
		return daysValue(items[i].DiasDeEstoque) < daysValue(items[j].DiasDeEstoque)
	})

	out := map[string]any{
		"dias_cobertura_desejada": coverage,
		"base_de_vendas":          fmt.Sprintf("últimos %d dias", purchaseSalesDays),
		"produtos_para_repor":     len(items),
		"custo_total_estimado":    round2(totalCost),
		"metodo":                  "sugestão = média diária vendida × dias de cobertura − estoque atual. Custo pelo preço de custo cadastrado.",
		"limitacoes":              "Produtos sem venda no período não aparecem. Variações com o mesmo nome são somadas. Não considera prazo de entrega do fornecedor.",
	}
	if len(items) > maxListItems {
		out["aviso"] = fmt.Sprintf("Mostrando os %d mais urgentes de %d.", maxListItems, len(items))
		items = items[:maxListItems]
	}
	if items == nil {
		items = []purchaseItem{}
	}
	out["produtos"] = items
	return out, nil
}

func normalizeName(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func daysValue(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return -1 // esgotado vem primeiro
}

// ---------- agenda_financeira ----------

type billItem struct {
	Vencimento string  `json:"vencimento"`
	Fornecedor string  `json:"fornecedor"`
	Descricao  string  `json:"descricao"`
	EmAberto   float64 `json:"em_aberto"`
}

// payablesOpen contas a pagar em aberto (não pagas nem canceladas) entre start e end
func (s *Service) payablesOpen(ctx context.Context, companyID uuid.UUID, start, end time.Time) (float64, []billItem, error) {
	r, err := s.report(ctx, companyID, reportsDomain.ReportBillsPayable, start, end)
	if err != nil {
		return 0, nil, err
	}
	iStatus, iDue := columnIndex(r, "status"), columnIndex(r, "due_date")
	iVendor, iDesc := columnIndex(r, "vendor"), columnIndex(r, "description")
	var total float64
	var items []billItem
	for _, row := range r.Rows {
		if iStatus >= 0 {
			if st := fmt.Sprint(row[iStatus]); st == "Pago" || st == "Cancelado" {
				continue
			}
		}
		open := cell(r, row, "amount") - cell(r, row, "amount_paid")
		if open <= 0 {
			continue
		}
		total += open
		item := billItem{EmAberto: round2(open)}
		if iDue >= 0 {
			item.Vencimento = fmt.Sprint(plainValue(row[iDue]))
		}
		if iVendor >= 0 {
			item.Fornecedor = fmt.Sprint(row[iVendor])
		}
		if iDesc >= 0 {
			item.Descricao = fmt.Sprint(row[iDesc])
		}
		items = append(items, item)
	}
	return round2(total), items, nil
}

// receivablesOpen saldo de parcelas a receber com vencimento entre start e end
func (s *Service) receivablesOpen(ctx context.Context, companyID uuid.UUID, start, end time.Time) (float64, error) {
	r, err := s.report(ctx, companyID, reportsDomain.ReportOpenInstallments, start, end)
	if err != nil {
		return 0, err
	}
	var total float64
	for _, row := range r.Rows {
		total += cell(r, row, "balance")
	}
	return round2(total), nil
}

func (s *Service) toolFinancialAgenda(ctx context.Context, companyID uuid.UUID, args toolArgs) (any, error) {
	days := clamp(args.int("dias", defaultAgendaDays), 1, 90)
	today, err := s.companyToday(ctx, companyID)
	if err != nil {
		return nil, err
	}
	pastStart, yesterday := today.AddDate(0, 0, -overdueLookbackDays), today.AddDate(0, 0, -1)
	ahead := today.AddDate(0, 0, days)

	payOverdue, _, err := s.payablesOpen(ctx, companyID, pastStart, yesterday)
	if err != nil {
		return nil, err
	}
	payUpcoming, upcoming, err := s.payablesOpen(ctx, companyID, today, ahead)
	if err != nil {
		return nil, err
	}
	recOverdue, err := s.receivablesOpen(ctx, companyID, pastStart, yesterday)
	if err != nil {
		return nil, err
	}
	recUpcoming, err := s.receivablesOpen(ctx, companyID, today, ahead)
	if err != nil {
		return nil, err
	}

	sort.SliceStable(upcoming, func(i, j int) bool { return upcoming[i].Vencimento < upcoming[j].Vencimento })
	out := map[string]any{
		"periodo": map[string]string{"inicio": today.Format(dateLayout), "fim": ahead.Format(dateLayout)},
		"legenda": "a_pagar = a empresa deve a fornecedores; a_receber = clientes devem à empresa (cobrança)",
		"a_pagar": map[string]any{
			"vencido":           payOverdue,
			"vence_no_periodo":  payUpcoming,
			"total_compromisso": round2(payOverdue + payUpcoming),
		},
		"a_receber_crediario": map[string]any{
			"vencido":          recOverdue,
			"vence_no_periodo": recUpcoming,
		},
		"saldo_previsto_periodo": round2(recUpcoming - payUpcoming),
		"observacao": "A receber considera só parcelas do crediário; vendas à vista futuras não entram. " +
			"Saldo previsto = parcelas a receber no período − contas a pagar no período (sem considerar vencidos).",
	}
	if len(upcoming) > maxListItems {
		out["aviso"] = fmt.Sprintf("Mostrando as %d próximas contas de %d.", maxListItems, len(upcoming))
		upcoming = upcoming[:maxListItems]
	}
	if upcoming == nil {
		upcoming = []billItem{}
	}
	out["proximas_contas_a_pagar"] = upcoming
	return out, nil
}

// ---------- resumo_negocio ----------

func (s *Service) toolBusinessSummary(ctx context.Context, companyID uuid.UUID, args toolArgs) (any, error) {
	today, err := s.companyToday(ctx, companyID)
	if err != nil {
		return nil, err
	}

	todayTotals, err := s.salesTotals(ctx, companyID, today, today)
	if err != nil {
		return nil, err
	}
	curStart, curEnd, prevStart, prevEnd := samePeriodLastMonth(today)
	month, err := s.salesTotals(ctx, companyID, curStart, curEnd)
	if err != nil {
		return nil, err
	}
	prevMonth, err := s.salesTotals(ctx, companyID, prevStart, prevEnd)
	if err != nil {
		return nil, err
	}

	lowStock, err := s.toolLowStock(ctx, companyID, args)
	if err != nil {
		return nil, err
	}
	low := lowStock.(map[string]any)

	pastStart, yesterday := today.AddDate(0, 0, -overdueLookbackDays), today.AddDate(0, 0, -1)
	recOverdue, err := s.receivablesOpen(ctx, companyID, pastStart, yesterday)
	if err != nil {
		return nil, err
	}
	payOverdue, _, err := s.payablesOpen(ctx, companyID, pastStart, yesterday)
	if err != nil {
		return nil, err
	}
	payWeek, _, err := s.payablesOpen(ctx, companyID, today, today.AddDate(0, 0, 7))
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"hoje": map[string]any{
			"data":                 today.Format(dateLayout),
			"faturamento":          todayTotals.Faturamento,
			"quantidade_de_vendas": todayTotals.Vendas,
			"observacao":           "o dia ainda está em andamento",
		},
		"mes_ate_hoje": map[string]any{
			"faturamento":                     month.Faturamento,
			"quantidade_de_vendas":            month.Vendas,
			"ticket_medio":                    month.TicketMedio,
			"lucro_bruto":                     month.LucroBruto,
			"mesmo_periodo_mes_anterior":      prevMonth.Faturamento,
			"variacao_faturamento_percentual": variation(month.Faturamento, prevMonth.Faturamento),
		},
		"estoque": map[string]any{
			"produtos_estoque_baixo": low["total_produtos"],
			"zerados_ou_negativos":   low["zerados_ou_negativos"],
		},
		"financeiro": map[string]any{
			"clientes_devem_parcelas_vencidas":       recOverdue,
			"empresa_deve_contas_vencidas":           payOverdue,
			"empresa_deve_pagar_nos_proximos_7_dias": payWeek,
			"legenda":                                "contas a pagar = a empresa deve a fornecedores; parcelas a receber = clientes devem à empresa (cobrança)",
		},
	}, nil
}
