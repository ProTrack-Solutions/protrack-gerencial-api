package service

import (
	"context"
	"testing"
	"time"

	reportsDomain "github.com/ProTrack-Solutions/protrack-api/internal/reports/domain"
	"github.com/google/uuid"
)

func cols(keys ...string) []reportsDomain.Column {
	out := make([]reportsDomain.Column, len(keys))
	for i, k := range keys {
		out[i] = reportsDomain.Column{Key: k, Label: k}
	}
	return out
}

func TestSamePeriodLastMonth(t *testing.T) {
	cases := []struct {
		today                        string
		curStart, prevStart, prevEnd string
	}{
		{"2026-11-20", "2026-11-01", "2026-10-01", "2026-10-20"},
		// 31/03: fevereiro não tem dia 31, para no último dia do mês
		{"2026-03-31", "2026-03-01", "2026-02-01", "2026-02-28"},
		{"2026-01-15", "2026-01-01", "2025-12-01", "2025-12-15"},
	}
	for _, c := range cases {
		today, _ := time.Parse(dateLayout, c.today)
		cs, ce, ps, pe := samePeriodLastMonth(today)
		got := []string{cs.Format(dateLayout), ce.Format(dateLayout), ps.Format(dateLayout), pe.Format(dateLayout)}
		want := []string{c.curStart, c.today, c.prevStart, c.prevEnd}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s: got %v, want %v", c.today, got, want)
				break
			}
		}
	}
}

func TestComparePeriods(t *testing.T) {
	day := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	r := &fakeReports{now: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC), reports: map[reportsDomain.ReportType]reportsDomain.Report{
		reportsDomain.ReportSalesByDay: {
			Columns: cols("day", "sales", "subtotal", "discount", "total", "ticket", "profit"),
			Rows: [][]any{
				{day, int64(2), 110.0, 10.0, 100.0, 50.0, 40.0},
				{day, int64(3), 300.0, 0.0, 300.0, 100.0, 120.0},
			},
		},
	}}
	s := newTestService(&fakeLLM{}, r)

	out, err := s.toolComparePeriods(context.Background(), uuid.New(), toolArgs{})
	if err != nil {
		t.Fatal(err)
	}
	m := out.(map[string]any)
	cur := m["periodo_atual"].(salesTotals)
	if cur.Faturamento != 400 || cur.Vendas != 5 || cur.TicketMedio != 80 || cur.LucroBruto != 160 || cur.MargemBrutaP != 40 {
		t.Fatalf("totais = %+v", cur)
	}
	if cur.Inicio != "2026-11-01" || m["periodo_anterior"].(salesTotals).Fim != "2026-10-20" {
		t.Fatalf("períodos padrão errados: %+v", m)
	}
	// Mesmo fake nos dois períodos: variação zero
	if m["variacao_percentual"].(map[string]any)["faturamento"] != 0.0 {
		t.Fatalf("variação = %+v", m["variacao_percentual"])
	}

	if _, err := s.toolComparePeriods(context.Background(), uuid.New(), toolArgs{"periodo_atual_inicio": "01/11/2026"}); err == nil {
		t.Fatal("data inválida deveria dar erro")
	}
}

func TestVariation(t *testing.T) {
	if variation(150, 100) != 50.0 || variation(0, 0) != 0.0 {
		t.Fatal("variação básica errada")
	}
	if _, ok := variation(10, 0).(string); !ok {
		t.Fatal("base zero deveria virar texto explicativo")
	}
}

func TestOverdueCustomers(t *testing.T) {
	r := &fakeReports{now: time.Now(), reports: map[reportsDomain.ReportType]reportsDomain.Report{
		reportsDomain.ReportOpenInstallments: {
			Columns: cols("due_date", "customer", "phone", "installment", "situation", "days_overdue", "amount", "balance"),
			Rows: [][]any{
				{nil, "Ana", "11 9999", "1/3", "Vencida", int32(40), 100.0, 100.0},
				{nil, "Ana", "11 9999", "2/3", "Vencida", int32(10), 100.0, 80.0},
				{nil, "Bruno", "", "1/1", "Vencida", int32(5), 500.0, 500.0},
				{nil, "Carla", "", "1/2", "A vencer", int32(0), 300.0, 300.0},
			},
		},
	}}
	out, err := newTestService(&fakeLLM{}, r).toolOverdueCustomers(context.Background(), uuid.New(), toolArgs{})
	if err != nil {
		t.Fatal(err)
	}
	m := out.(map[string]any)
	list := m["clientes"].([]debtor)
	if m["total_vencido"] != 680.0 || len(list) != 2 {
		t.Fatalf("resultado = %+v", m)
	}
	if list[0].Cliente != "Bruno" || list[1].Cliente != "Ana" || list[1].ParcelasVenc != 2 || list[1].MaiorAtrasoDias != 40 || list[1].TotalVencido != 180 {
		t.Fatalf("agrupamento = %+v", list)
	}
}

func TestPurchaseSuggestion(t *testing.T) {
	r := &fakeReports{now: time.Now(), reports: map[reportsDomain.ReportType]reportsDomain.Report{
		// 60 dias de vendas
		reportsDomain.ReportProductsABC: {
			Columns: cols("class", "product", "category", "quantity", "net"),
			Rows: [][]any{
				{"A", "Camiseta", "Roupas", int64(120), 0.0}, // 2/dia
				{"B", "Calça", "Roupas", int64(30), 0.0},     // 0,5/dia
				{"C", "Boné", "Acessórios", int64(6), 0.0},   // 0,1/dia
			},
		},
		reportsDomain.ReportInventory: {
			Columns: cols("product", "category", "barcode", "unit", "quantity", "cost_price"),
			Rows: [][]any{
				{"Camiseta", "Roupas", "", "UN", int32(10), 20.0}, // dura 5 dias, precisa 60 -> comprar 50
				{"Calça", "Roupas", "", "UN", int32(0), 50.0},     // esgotada, precisa 15
				{"Boné", "Acessórios", "", "UN", int32(10), 5.0},  // dura 100 dias: não compra
				{"Arroz", "Mercearia", "", "KG", "Granel", 3.0},
			},
		},
	}}
	out, err := newTestService(&fakeLLM{}, r).toolPurchaseSuggestion(context.Background(), uuid.New(), toolArgs{})
	if err != nil {
		t.Fatal(err)
	}
	m := out.(map[string]any)
	items := m["produtos"].([]purchaseItem)
	if len(items) != 2 {
		t.Fatalf("itens = %+v", items)
	}
	// Esgotado primeiro
	if items[0].Produto != "Calça" || items[0].DiasDeEstoque != "esgotado" || items[0].SugestaoCompra != 15 || items[0].CustoEstimado != 750 {
		t.Fatalf("calça = %+v", items[0])
	}
	if items[1].Produto != "Camiseta" || items[1].DiasDeEstoque != 5.0 || items[1].SugestaoCompra != 50 || items[1].CustoEstimado != 1000 {
		t.Fatalf("camiseta = %+v", items[1])
	}
	if m["custo_total_estimado"] != 1750.0 {
		t.Fatalf("custo total = %v", m["custo_total_estimado"])
	}
}

func TestFinancialAgenda(t *testing.T) {
	due := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	r := &fakeReports{now: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC), reports: map[reportsDomain.ReportType]reportsDomain.Report{
		reportsDomain.ReportBillsPayable: {
			Columns: cols("due_date", "vendor", "category", "description", "status", "amount", "amount_paid", "payment_date"),
			Rows: [][]any{
				{due, "Fornecedor A", "", "Aluguel", "Pendente", 1000.0, 0.0, nil},
				{due, "Fornecedor B", "", "Luz", "Parcial", 300.0, 100.0, nil},
				{due, "Fornecedor C", "", "Água", "Pago", 80.0, 80.0, due},
				{due, "Fornecedor D", "", "Velha", "Cancelado", 999.0, 0.0, nil},
			},
		},
		reportsDomain.ReportOpenInstallments: {
			Columns: cols("due_date", "customer", "phone", "installment", "situation", "days_overdue", "amount", "balance"),
			Rows:    [][]any{{due, "Ana", "", "1/1", "A vencer", int32(0), 500.0, 500.0}},
		},
	}}
	out, err := newTestService(&fakeLLM{}, r).toolFinancialAgenda(context.Background(), uuid.New(), toolArgs{})
	if err != nil {
		t.Fatal(err)
	}
	m := out.(map[string]any)
	pay := m["a_pagar"].(map[string]any)
	if pay["vence_no_periodo"] != 1200.0 {
		t.Fatalf("a pagar = %+v (deveria ignorar pagas e canceladas)", pay)
	}
	if m["saldo_previsto_periodo"] != -700.0 {
		t.Fatalf("saldo = %v", m["saldo_previsto_periodo"])
	}
	if items := m["proximas_contas_a_pagar"].([]billItem); len(items) != 2 || items[0].Vencimento != "2026-11-25" {
		t.Fatalf("próximas = %+v", items)
	}
}

func TestBusinessSummaryRuns(t *testing.T) {
	r := &fakeReports{now: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC), reports: map[reportsDomain.ReportType]reportsDomain.Report{
		reportsDomain.ReportSalesByDay:       {Columns: cols("day", "sales", "subtotal", "discount", "total", "ticket", "profit")},
		reportsDomain.ReportInventory:        inventoryReport(),
		reportsDomain.ReportOpenInstallments: {Columns: cols("balance")},
		reportsDomain.ReportBillsPayable:     {Columns: cols("status", "amount", "amount_paid")},
	}}
	out, err := newTestService(&fakeLLM{}, r).toolBusinessSummary(context.Background(), uuid.New(), toolArgs{})
	if err != nil {
		t.Fatal(err)
	}
	if out.(map[string]any)["estoque"].(map[string]any)["produtos_estoque_baixo"] != 2 {
		t.Fatalf("resumo = %+v", out)
	}
}

func TestAllToolsRegistered(t *testing.T) {
	s := newTestService(&fakeLLM{}, &fakeReports{})
	for _, name := range []string{
		"consultar_relatorio", "produtos_estoque_baixo", "projecao_vendas", "buscar_produto", "ficha_cliente", "consulta_vendas", "calcular",
		"resumo_negocio", "comparar_periodos", "inadimplencia_clientes", "sugestao_compra", "agenda_financeira",
	} {
		if _, ok := s.tools[name]; !ok {
			t.Errorf("ferramenta %s não registrada", name)
		}
	}
}
