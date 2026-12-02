package service

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	pgconv "github.com/ProTrack-Solutions/protrack-api/internal/adapters/pgtype"
	customerDomain "github.com/ProTrack-Solutions/protrack-api/internal/customer_profile/domain"
	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	reportsDomain "github.com/ProTrack-Solutions/protrack-api/internal/reports/domain"
	"github.com/google/uuid"
)

// Perguntas sobre UM produto ou UM cliente ("quanto vendi da camiseta azul M?",
// "quanto o João me deve?"). Os dados vêm de consultas existentes do
// customer_profile e de uma query própria (sqlc/queries/assistant.sql).

const (
	defaultProductDays  = 30
	maxProductVariants  = 30
	maxCustomerMatches  = 5
	maxCustomerSales    = 5
	maxCustomerInstalls = 10
)

// ProductSearcher busca produtos com estoque e vendas no período
type ProductSearcher interface {
	AssistantSearchProducts(ctx context.Context, arg db.AssistantSearchProductsParams) ([]db.AssistantSearchProductsRow, error)
}

// CustomerProfiles o que a Bia usa do módulo customer_profile
type CustomerProfiles interface {
	Browse(ctx context.Context, companyId uuid.UUID, params customerDomain.BrowseParams) (customerDomain.BrowseResponse, error)
	Profile(ctx context.Context, companyId, customerId uuid.UUID) (customerDomain.Profile, error)
}

func catalogTools() []tool {
	return []tool{
		newTool(
			"buscar_produto",
			"Busca um produto específico (por nome, modelo, cor, tamanho, categoria ou código de barras) e traz, para cada variação, "+
				"o estoque atual, preços, margem, quanto vendeu no período, quantos dias o estoque dura e a última venda. "+
				"Use para 'quanto vendi da camiseta azul M', 'qual o estoque do produto X', 'quanto custa o Y'.",
			map[string]any{
				"termo":       map[string]any{"type": "string", "description": "O que buscar, ex.: \"camiseta azul M\" ou um código de barras."},
				"data_inicio": map[string]any{"type": "string", "description": fmt.Sprintf("Início do período de vendas AAAA-MM-DD. Omitir = últimos %d dias.", defaultProductDays)},
				"data_fim":    map[string]any{"type": "string", "description": "Fim do período de vendas AAAA-MM-DD (inclusivo). Omitir = hoje."},
			},
			(*Service).toolSearchProduct,
		),
		newTool(
			"ficha_cliente",
			"Ficha de um cliente específico (busca por nome, CPF ou telefone): total comprado, número de compras, ticket médio, "+
				"primeira e última compra, saldo devedor, valor vencido, vale-troca, parcelas em aberto e últimas compras. "+
				"Use para 'quanto o João me deve', 'quando a Maria comprou pela última vez'. Se vier mais de um cliente, pergunte qual.",
			map[string]any{
				"busca": map[string]any{"type": "string", "description": "Nome (ou parte), CPF ou telefone do cliente."},
			},
			(*Service).toolCustomerProfile,
		),
	}
}

// ---------- buscar_produto ----------

type productVariant struct {
	Produto       string  `json:"produto"`
	Modelo        string  `json:"modelo,omitempty"`
	Cor           string  `json:"cor,omitempty"`
	Tamanho       string  `json:"tamanho,omitempty"`
	CodigoBarras  string  `json:"codigo_barras,omitempty"`
	Categoria     string  `json:"categoria"`
	Estoque       any     `json:"estoque"`
	EstoqueBaixo  bool    `json:"estoque_baixo,omitempty"`
	PrecoVenda    float64 `json:"preco_venda"`
	PrecoCusto    float64 `json:"preco_custo"`
	MargemPct     float64 `json:"margem_percentual"`
	VendidoQtd    int32   `json:"vendido_qtd_periodo"`
	VendidoValor  float64 `json:"vendido_valor_periodo"`
	LucroPeriodo  float64 `json:"lucro_bruto_periodo"`
	DiasDeEstoque any     `json:"dias_de_estoque,omitempty"`
	UltimaVenda   string  `json:"ultima_venda,omitempty"`
}

func (s *Service) toolSearchProduct(ctx context.Context, companyID uuid.UUID, args toolArgs) (any, error) {
	if s.products == nil {
		return nil, fmt.Errorf("busca de produtos indisponível")
	}
	term := args.str("termo")
	if term == "" {
		return nil, fmt.Errorf("informe o parâmetro 'termo' com o nome ou código do produto")
	}

	_, now, err := s.reports.CompanyClock(ctx, companyID)
	if err != nil {
		return nil, err
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	start, end := today.AddDate(0, 0, -(defaultProductDays-1)), today
	if v := args.str("data_inicio"); v != "" {
		if start, err = time.Parse(dateLayout, v); err != nil {
			return nil, fmt.Errorf("%w: data_inicio deve estar no formato AAAA-MM-DD", reportsDomain.ErrInvalidReportParams)
		}
	}
	if v := args.str("data_fim"); v != "" {
		if end, err = time.Parse(dateLayout, v); err != nil {
			return nil, fmt.Errorf("%w: data_fim deve estar no formato AAAA-MM-DD", reportsDomain.ErrInvalidReportParams)
		}
	}
	if end.Before(start) {
		return nil, fmt.Errorf("%w: a data final não pode ser anterior à inicial", reportsDomain.ErrInvalidReportParams)
	}
	days := int(end.Sub(start).Hours()/24) + 1

	rows, err := s.products.AssistantSearchProducts(ctx, db.AssistantSearchProductsParams{
		CompanyID:  pgconv.ParseUUIDToPgType(companyID),
		Search:     term,
		MaxResults: maxProductVariants + 1, // +1 para saber se cortou
		Tz:         now.Location().String(),
		StartDate:  pgconv.ToPgDate(start),
		EndDate:    pgconv.ToPgDate(end.AddDate(0, 0, 1)), // a query usa [início, fim)
	})
	if err != nil {
		return nil, err
	}

	out := map[string]any{
		"busca":   term,
		"periodo": map[string]any{"inicio": start.Format(dateLayout), "fim": end.Format(dateLayout), "dias": days},
	}
	if len(rows) == 0 {
		out["encontrados"] = 0
		out["aviso"] = "Nenhum produto encontrado com esse termo. Peça outro nome, parte do nome ou o código de barras."
		return out, nil
	}
	if len(rows) > maxProductVariants {
		rows = rows[:maxProductVariants]
		out["aviso"] = fmt.Sprintf("Mais de %d variações encontradas: mostrando as primeiras. Se for um produto específico, peça um termo mais preciso (cor, tamanho).", maxProductVariants)
	}

	threshold := s.lowStockThreshold(ctx, companyID)
	variants := make([]productVariant, 0, len(rows))
	names := map[string]bool{}
	var stockTotal int64
	var soldQty int32
	var soldNet, soldCost float64
	for _, r := range rows {
		v := productVariant{
			Produto:      r.Name,
			Modelo:       r.ModelName,
			Cor:          r.Color,
			Tamanho:      r.Size,
			CodigoBarras: r.Barcode,
			Categoria:    r.CategoryName,
			PrecoVenda:   round2(r.SalePrice),
			PrecoCusto:   round2(r.CostPrice),
			MargemPct:    marginPct(r.SalePrice, r.CostPrice),
			VendidoQtd:   r.SoldQuantity,
			VendidoValor: round2(r.SoldNet),
			LucroPeriodo: round2(r.SoldNet - r.SoldCost),
		}
		if r.SellInBulk {
			v.Estoque = "granel (sem controle de saldo)"
		} else {
			v.Estoque = r.Quantity
			v.EstoqueBaixo = float64(r.Quantity) < threshold
			stockTotal += int64(r.Quantity)
			v.DiasDeEstoque = coverageDays(r.Quantity, r.SoldQuantity, days)
		}
		if r.LastSaleAt.Valid {
			v.UltimaVenda = r.LastSaleAt.Time.In(now.Location()).Format(dateLayout)
		} else {
			v.UltimaVenda = "nunca vendido"
		}
		names[strings.ToLower(firstNonEmpty(r.ModelName, r.Name))] = true
		soldQty += r.SoldQuantity
		soldNet += r.SoldNet
		soldCost += r.SoldCost
		variants = append(variants, v)
	}

	out["encontrados"] = len(variants)
	out["produtos_distintos"] = len(names)
	if len(names) > 1 {
		out["observacao"] = "A busca encontrou produtos diferentes. Se o usuário quis um só, responda sobre ele ou pergunte qual."
	}
	out["totais"] = map[string]any{
		"estoque_total":         stockTotal,
		"vendido_qtd_periodo":   soldQty,
		"vendido_valor_periodo": round2(soldNet),
		"lucro_bruto_periodo":   round2(soldNet - soldCost),
	}
	out["limite_estoque_baixo"] = threshold
	out["variacoes"] = variants
	return out, nil
}

func marginPct(sale, cost float64) float64 {
	if sale <= 0 {
		return 0
	}
	return round2((sale - cost) / sale * 100)
}

// coverageDays quantos dias o estoque dura no ritmo de venda do período
func coverageDays(stock, sold int32, days int) any {
	if stock <= 0 {
		return "esgotado"
	}
	if sold <= 0 || days <= 0 {
		return "sem vendas no período"
	}
	return math.Round(float64(stock)/(float64(sold)/float64(days))*10) / 10
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// ---------- ficha_cliente ----------

func (s *Service) toolCustomerProfile(ctx context.Context, companyID uuid.UUID, args toolArgs) (any, error) {
	if s.customers == nil {
		return nil, fmt.Errorf("ficha de cliente indisponível")
	}
	search := args.str("busca")
	if search == "" {
		return nil, fmt.Errorf("informe o parâmetro 'busca' com o nome, CPF ou telefone do cliente")
	}

	found, err := s.customers.Browse(ctx, companyID, customerDomain.BrowseParams{
		Page: 1, PerPage: maxCustomerMatches, Search: search, Status: "all", Sort: "name",
	})
	if err != nil {
		return nil, err
	}
	if len(found.Data) == 0 {
		return map[string]any{
			"busca":       search,
			"encontrados": 0,
			"aviso":       "Nenhum cliente encontrado. Peça o nome completo, parte do nome, CPF ou telefone.",
		}, nil
	}

	// Vários parecidos e nenhum com o nome exato: devolve a lista para a IA perguntar qual
	chosen := found.Data[0]
	if len(found.Data) > 1 {
		exact := -1
		for i, c := range found.Data {
			if strings.EqualFold(strings.TrimSpace(c.FullName), search) {
				exact = i
				break
			}
		}
		if exact < 0 {
			candidates := make([]map[string]any, 0, len(found.Data))
			for _, c := range found.Data {
				item := map[string]any{"nome": c.FullName, "cidade": c.City, "saldo_devedor": round2(c.BalanceDue)}
				if c.LastPurchaseAt != nil {
					item["ultima_compra"] = c.LastPurchaseAt.Format(dateLayout)
				}
				candidates = append(candidates, item)
			}
			return map[string]any{
				"busca":       search,
				"encontrados": found.Total,
				"aviso":       "Mais de um cliente encontrado: MOSTRE ao usuário os nomes da lista abaixo (com cidade ou última compra para diferenciar) e pergunte qual deles ele quer.",
				"clientes":    candidates,
			}, nil
		}
		chosen = found.Data[exact]
	}

	p, err := s.customers.Profile(ctx, companyID, chosen.ID)
	if err != nil {
		return nil, err
	}
	return customerSummary(p), nil
}

// customerSummary o que a IA precisa saber do cliente. Ficam de fora dados
// pessoais que não ajudam a responder (CPF, RG, endereço, data de nascimento).
func customerSummary(p customerDomain.Profile) map[string]any {
	out := map[string]any{
		"nome":             p.FullName,
		"ativo":            p.Active,
		"cliente_desde":    p.CreatedAt.Format(dateLayout),
		"cidade":           strings.TrimSpace(strings.Join(nonEmpty(p.AddressCity, p.AddressState), "/")),
		"telefone":         firstNonEmpty(p.Whatsapp, p.MobilePhone, p.HomePhone),
		"compras":          p.PurchasesCount,
		"total_comprado":   round2(p.PurchasesTotal),
		"ticket_medio":     round2(p.AverageTicket),
		"total_devolvido":  round2(p.ReturnedTotal),
		"saldo_devedor":    round2(p.BalanceDue),
		"valor_vencido":    round2(p.OverdueTotal),
		"vale_troca":       round2(p.StoreCredit),
		"perfil_de_compra": p.Insights,
	}
	if p.FirstPurchaseAt != nil {
		out["primeira_compra"] = p.FirstPurchaseAt.Format(dateLayout)
	}
	if p.LastPurchaseAt != nil {
		out["ultima_compra"] = p.LastPurchaseAt.Format(dateLayout)
	}

	installments := make([]map[string]any, 0, min(len(p.OpenInstallments), maxCustomerInstalls))
	for _, in := range p.OpenInstallments[:min(len(p.OpenInstallments), maxCustomerInstalls)] {
		installments = append(installments, map[string]any{
			"parcela":    fmt.Sprintf("%d/%d", in.InstallmentNumber, in.TotalInstallments),
			"vencimento": in.DueDate,
			"saldo":      round2(in.Balance),
			"vencida":    in.Overdue,
		})
	}
	out["parcelas_em_aberto"] = installments

	sales := make([]map[string]any, 0, min(len(p.RecentSales), maxCustomerSales))
	for _, sale := range p.RecentSales[:min(len(p.RecentSales), maxCustomerSales)] {
		sales = append(sales, map[string]any{
			"data":      sale.CreatedAt.Format(dateLayout),
			"valor":     round2(sale.TotalAmount),
			"pagamento": sale.PaymentMethod,
			"status":    sale.Status,
			"produtos":  sale.Products,
		})
	}
	out["ultimas_compras"] = sales
	return out
}

func nonEmpty(values ...string) []string {
	var out []string
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	return out
}
