package service

import (
	"context"
	"testing"
	"time"

	customerDomain "github.com/ProTrack-Solutions/protrack-api/internal/customer_profile/domain"
	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type fakeProducts struct {
	rows []db.AssistantSearchProductsRow
	got  db.AssistantSearchProductsParams
}

func (f *fakeProducts) AssistantSearchProducts(_ context.Context, arg db.AssistantSearchProductsParams) ([]db.AssistantSearchProductsRow, error) {
	f.got = arg
	return f.rows, nil
}

type fakeCustomers struct {
	browse    []customerDomain.CustomerRow
	profile   customerDomain.Profile
	profileID uuid.UUID
}

func (f *fakeCustomers) Browse(_ context.Context, _ uuid.UUID, p customerDomain.BrowseParams) (customerDomain.BrowseResponse, error) {
	return customerDomain.BrowseResponse{Data: f.browse, Total: int64(len(f.browse))}, nil
}

func (f *fakeCustomers) Profile(_ context.Context, _ uuid.UUID, id uuid.UUID) (customerDomain.Profile, error) {
	f.profileID = id
	return f.profile, nil
}

func catalogService(p ProductSearcher, c CustomerProfiles) *Service {
	r := &fakeReports{now: time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)}
	return NewService(&fakeLLM{}, Deps{Reports: r, Settings: fakeSettings{v: 5}, Products: p, Customers: c}, Config{})
}

func TestSearchProduct(t *testing.T) {
	lastSale := pgtype.Timestamptz{Time: time.Date(2026, 11, 28, 14, 0, 0, 0, time.UTC), Valid: true}
	p := &fakeProducts{rows: []db.AssistantSearchProductsRow{
		{Name: "Camiseta Azul M", ModelName: "Camiseta Básica", Color: "Azul", Size: "M", CategoryName: "Roupas",
			Quantity: 3, CostPrice: 20, SalePrice: 50, SoldQuantity: 30, SoldNet: 1500, SoldCost: 600, LastSaleAt: lastSale},
		{Name: "Camiseta Azul G", ModelName: "Camiseta Básica", Color: "Azul", Size: "G", CategoryName: "Roupas",
			Quantity: 0, CostPrice: 20, SalePrice: 50},
	}}
	out, err := catalogService(p, nil).toolSearchProduct(context.Background(), uuid.New(), toolArgs{"termo": "camiseta azul"})
	if err != nil {
		t.Fatal(err)
	}
	m := out.(map[string]any)

	// Padrão: últimos 30 dias, com o fim exclusivo na query
	if p.got.StartDate.Time.Format(dateLayout) != "2026-11-02" ||
		p.got.EndDate.Time.Format(dateLayout) != "2026-12-02" || p.got.Search != "camiseta azul" {
		t.Fatalf("parâmetros da query = %+v", p.got)
	}
	if m["produtos_distintos"] != 1 || m["encontrados"] != 2 {
		t.Fatalf("contagem = %+v", m)
	}
	vars := m["variacoes"].([]productVariant)
	m1 := vars[0]
	if m1.MargemPct != 60 || m1.LucroPeriodo != 900 || !m1.EstoqueBaixo || m1.DiasDeEstoque != 3.0 || m1.UltimaVenda != "2026-11-28" {
		t.Fatalf("variação M = %+v", m1)
	}
	if vars[1].DiasDeEstoque != "esgotado" || vars[1].UltimaVenda != "nunca vendido" {
		t.Fatalf("variação G = %+v", vars[1])
	}
	totals := m["totais"].(map[string]any)
	if totals["estoque_total"] != int64(3) || totals["vendido_valor_periodo"] != 1500.0 {
		t.Fatalf("totais = %+v", totals)
	}
}

func TestSearchProduct_NotFoundAndValidation(t *testing.T) {
	s := catalogService(&fakeProducts{}, nil)
	out, err := s.toolSearchProduct(context.Background(), uuid.New(), toolArgs{"termo": "xyz"})
	if err != nil || out.(map[string]any)["encontrados"] != 0 {
		t.Fatalf("não encontrado: %v %+v", err, out)
	}
	if _, err := s.toolSearchProduct(context.Background(), uuid.New(), toolArgs{}); err == nil {
		t.Fatal("sem termo deveria dar erro")
	}
	if _, err := s.toolSearchProduct(context.Background(), uuid.New(), toolArgs{"termo": "x", "data_inicio": "2026-12-10", "data_fim": "2026-12-01"}); err == nil {
		t.Fatal("período invertido deveria dar erro")
	}
}

func TestCustomerProfile_SingleMatch(t *testing.T) {
	id := uuid.New()
	last := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	c := &fakeCustomers{
		browse: []customerDomain.CustomerRow{{ID: id, FullName: "João Silva"}},
		profile: customerDomain.Profile{
			FullName: "João Silva", Cpf: "123.456.789-00", Rg: "99", AddressStreet: "Rua X",
			AddressCity: "Campinas", AddressState: "SP", Whatsapp: "19 99999-0000",
			PurchasesCount: 4, PurchasesTotal: 800, AverageTicket: 200, BalanceDue: 150, OverdueTotal: 50,
			LastPurchaseAt:   &last,
			OpenInstallments: []customerDomain.Installment{{InstallmentNumber: 2, TotalInstallments: 3, DueDate: "2026-11-10", Balance: 50, Overdue: true}},
			RecentSales:      []customerDomain.RecentSale{{CreatedAt: last, TotalAmount: 300, PaymentMethod: "installments", Products: "Jaqueta"}},
		},
	}
	out, err := catalogService(nil, c).toolCustomerProfile(context.Background(), uuid.New(), toolArgs{"busca": "joão"})
	if err != nil {
		t.Fatal(err)
	}
	m := out.(map[string]any)
	if c.profileID != id || m["saldo_devedor"] != 150.0 || m["valor_vencido"] != 50.0 || m["ultima_compra"] != "2026-11-20" || m["cidade"] != "Campinas/SP" {
		t.Fatalf("ficha = %+v", m)
	}
	// Dados pessoais que não ajudam a responder ficam de fora
	for _, k := range []string{"cpf", "rg", "endereco"} {
		if _, ok := m[k]; ok {
			t.Fatalf("não deveria mandar %s para a IA", k)
		}
	}
	if len(m["parcelas_em_aberto"].([]map[string]any)) != 1 || len(m["ultimas_compras"].([]map[string]any)) != 1 {
		t.Fatalf("listas = %+v", m)
	}
}

func TestCustomerProfile_AmbiguousAndExact(t *testing.T) {
	ana, anaPaula := uuid.New(), uuid.New()
	c := &fakeCustomers{browse: []customerDomain.CustomerRow{
		{ID: anaPaula, FullName: "Ana Paula"},
		{ID: ana, FullName: "Ana"},
	}}
	s := catalogService(nil, c)

	// "ana" bate exato com um deles: abre a ficha dele
	if _, err := s.toolCustomerProfile(context.Background(), uuid.New(), toolArgs{"busca": "Ana"}); err != nil || c.profileID != ana {
		t.Fatalf("deveria escolher o nome exato: %v %v", err, c.profileID)
	}

	// "an" é ambíguo: devolve os candidatos para a IA perguntar
	c.profileID = uuid.Nil
	out, err := s.toolCustomerProfile(context.Background(), uuid.New(), toolArgs{"busca": "an"})
	if err != nil {
		t.Fatal(err)
	}
	m := out.(map[string]any)
	if c.profileID != uuid.Nil || len(m["clientes"].([]map[string]any)) != 2 {
		t.Fatalf("deveria listar candidatos sem abrir ficha: %+v", m)
	}
}

func TestCatalogTools_UnavailableWithoutDeps(t *testing.T) {
	s := catalogService(nil, nil)
	if _, err := s.toolSearchProduct(context.Background(), uuid.New(), toolArgs{"termo": "x"}); err == nil {
		t.Fatal("sem ProductSearcher deveria dar erro")
	}
	if _, err := s.toolCustomerProfile(context.Background(), uuid.New(), toolArgs{"busca": "x"}); err == nil {
		t.Fatal("sem CustomerProfiles deveria dar erro")
	}
}
