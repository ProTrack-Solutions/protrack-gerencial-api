//go:build ollama

// Teste de integração com o Ollama de verdade (dados de relatório falsos).
// Roda só sob demanda:
//
//	OLLAMA_URL=http://localhost:11434 go test -tags ollama -v -run Ollama ./internal/assistant/service/
package service

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/ProTrack-Solutions/protrack-api/internal/assistant/llm"
	reportsDomain "github.com/ProTrack-Solutions/protrack-api/internal/reports/domain"
	"github.com/google/uuid"
)

func TestOllama_PicksTheRightTool(t *testing.T) {
	url := os.Getenv("OLLAMA_URL")
	if url == "" {
		url = "http://localhost:11434"
	}
	model := os.Getenv("OLLAMA_MODEL")
	if model == "" {
		model = "gpt-oss:20b"
	}
	client := llm.NewOllama(llm.OllamaConfig{BaseURL: url, Model: model, Think: "low", NumCtx: 16384})

	now := time.Date(2026, 11, 20, 15, 0, 0, 0, time.UTC)
	var dayRows [][]any
	for d := now.AddDate(0, 0, -100); d.Before(now); d = d.AddDate(0, 0, 1) {
		total := 1200.0
		if d.Weekday() == time.Saturday {
			total = 2500
		}
		if d.Weekday() == time.Sunday {
			total = 0
		}
		dayRows = append(dayRows, []any{time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC), int64(10), total, 0.0, total, total / 10, total * 0.4})
	}
	reports := &fakeReports{now: now, reports: map[reportsDomain.ReportType]reportsDomain.Report{
		reportsDomain.ReportInventory: inventoryReport(),
		reportsDomain.ReportProductsABC: {
			Columns: cols("class", "product", "category", "quantity", "net"),
			Rows:    [][]any{{"A", "Camiseta", "Roupas", int64(120), 6000.0}, {"B", "Calça", "Roupas", int64(30), 3000.0}},
		},
		reportsDomain.ReportOpenInstallments: {
			Columns: cols("due_date", "customer", "phone", "installment", "situation", "days_overdue", "amount", "balance"),
			Rows: [][]any{
				{now.AddDate(0, 0, -40), "Ana Souza", "11 98888-0000", "1/3", "Vencida", int32(40), 150.0, 150.0},
				{now.AddDate(0, 0, -5), "Bruno Lima", "11 97777-0000", "2/4", "Vencida", int32(5), 420.0, 420.0},
			},
		},
		reportsDomain.ReportBillsPayable: {
			Columns: cols("due_date", "vendor", "category", "description", "status", "amount", "amount_paid", "payment_date"),
			Rows:    [][]any{{now.AddDate(0, 0, 3), "Imobiliária", "Fixas", "Aluguel", "Pendente", 2500.0, 0.0, nil}},
		},
		reportsDomain.ReportSalesByDay: {
			Columns: []reportsDomain.Column{{Key: "day", Label: "Dia"}, {Key: "sales", Label: "Vendas"}, {Key: "subtotal", Label: "Bruto"}, {Key: "discount", Label: "Descontos"}, {Key: "total", Label: "Líquido"}, {Key: "ticket", Label: "Ticket médio"}, {Key: "profit", Label: "Lucro bruto"}},
			Rows:    dayRows,
		},
	}}
	s := NewService(client, reports, fakeSettings{v: 5}, Config{Timeout: 5 * time.Minute})

	cases := []struct {
		question string
		wantTool string
	}{
		{"Quantos produtos estão com estoque baixo?", "produtos_estoque_baixo"},
		{"Qual a minha projeção de vendas para este mês?", "projecao_vendas"},
		{"Como está meu negócio hoje?", "resumo_negocio"},
		{"Quem está me devendo? Quem devo cobrar primeiro?", "inadimplencia_clientes"},
		{"O que eu preciso comprar para repor o estoque?", "sugestao_compra"},
		{"Quem é você?", ""},
	}
	for _, tc := range cases {
		t.Run(tc.question, func(t *testing.T) {
			resp, err := s.Chat(context.Background(), uuid.New(), userChat(tc.question))
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("tools: %+v", resp.ToolsUsed)
			t.Logf("%.1fs\n%s", float64(resp.DurationMs)/1000, resp.Reply)

			found := tc.wantTool == ""
			for _, u := range resp.ToolsUsed {
				found = found || u.Name == tc.wantTool
			}
			if !found {
				t.Fatalf("esperava a ferramenta %s", tc.wantTool)
			}
			if resp.Reply == "" {
				t.Fatal("resposta vazia")
			}
		})
	}
}
