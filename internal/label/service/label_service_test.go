package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	companiesDomain "github.com/ProTrack-Solutions/protrack-api/internal/companies/domain"
	db "github.com/ProTrack-Solutions/protrack-api/internal/database/sqlc"
	"github.com/ProTrack-Solutions/protrack-api/internal/label/domain"
	productsDomain "github.com/ProTrack-Solutions/protrack-api/internal/products/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type fakeRepo struct {
	rows map[pgtype.UUID]db.LabelTemplate
}

func (f *fakeRepo) GetLabelTemplate(_ context.Context, id pgtype.UUID) (db.LabelTemplate, error) {
	row, ok := f.rows[id]
	if !ok {
		return row, pgx.ErrNoRows
	}
	return row, nil
}

func (f *fakeRepo) UpsertLabelTemplate(_ context.Context, arg db.UpsertLabelTemplateParams) error {
	f.rows[arg.CompanyID] = db.LabelTemplate{CompanyID: arg.CompanyID, Config: arg.Config, Logo: arg.Logo}
	return nil
}

func (f *fakeRepo) DeleteLabelTemplate(_ context.Context, id pgtype.UUID) error {
	delete(f.rows, id)
	return nil
}

type fakeProducts struct {
	product productsDomain.ProductResponse
}

func (f fakeProducts) GetCompanyProductById(context.Context, uuid.UUID, uuid.UUID) (productsDomain.ProductResponse, error) {
	return f.product, nil
}

type fakeCompanies struct{}

func (fakeCompanies) GetCompanyByID(context.Context, uuid.UUID) (companiesDomain.CompanyResponse, error) {
	return companiesDomain.CompanyResponse{Name: "Loja Exemplo LTDA", TradeName: "Loja Exemplo"}, nil
}

func newTestService() *Service {
	return NewService(
		fakeProducts{productsDomain.ProductResponse{
			Name: "Camiseta Básica Azul M", ModelName: "Camiseta Básica", Color: "Azul", Size: "M",
			Description: "Malha 100% algodão, gola redonda", SalePrice: 1234.5, Barcode: "7891234567895", Quantity: 3,
		}},
		fakeCompanies{},
		&fakeRepo{rows: map[pgtype.UUID]db.LabelTemplate{}},
	)
}

func logoDataURL() string {
	img := image.NewNRGBA(image.Rect(0, 0, 200, 100))
	for x := 0; x < 200; x++ {
		for y := 0; y < 100; y++ {
			if (x-100)*(x-100)+(y-50)*(y-50)*4 < 10000 {
				img.Set(x, y, color.NRGBA{R: 30, G: 90, B: 200, A: 255})
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// thermalConfig é um rolo de uma etiqueta 60 x 40 mm usando todos os campos
func thermalConfig() domain.Config {
	return domain.Config{
		Paper: domain.Paper{PageWidth: 60, PageHeight: 40, LabelWidth: 60, LabelHeight: 40, Columns: 1, Rows: 1},
		Elements: []domain.Element{
			{ID: "1", Type: domain.ElementLogo, X: 2, Y: 2, Width: 18, Height: 9, Align: "left"},
			{ID: "2", Type: domain.ElementCompanyName, X: 22, Y: 2, Width: 36, Height: 4, FontSize: 9, Bold: true, Align: "right"},
			{ID: "3", Type: domain.ElementText, Text: "Troca em até 30 dias", X: 22, Y: 7, Width: 36, Height: 3, FontSize: 6, Align: "right"},
			{ID: "4", Type: domain.ElementName, X: 2, Y: 12, Width: 34, Height: 8, FontSize: 9, Bold: true, Align: "left"},
			{ID: "5", Type: domain.ElementDescription, X: 2, Y: 20, Width: 34, Height: 3, FontSize: 6, Align: "left"},
			{ID: "6", Type: domain.ElementPrice, X: 37, Y: 12, Width: 21, Height: 7, FontSize: 16, Bold: true, Align: "right"},
			{ID: "7", Type: domain.ElementColor, X: 37, Y: 20, Width: 14, Height: 3, FontSize: 7, Align: "right"},
			{ID: "8", Type: domain.ElementSize, X: 52, Y: 20, Width: 6, Height: 3, FontSize: 8, Bold: true, Align: "right"},
			{ID: "9", Type: domain.ElementBarcode, X: 2, Y: 24, Width: 56, Height: 11, Align: "center"},
			{ID: "10", Type: domain.ElementBarcodeNumber, X: 2, Y: 35.5, Width: 56, Height: 3, FontSize: 7, Align: "center"},
		},
	}
}

// dumpPDF guarda o PDF para inspeção visual quando LABEL_PDF_DIR está definido
func dumpPDF(t *testing.T, name string, pdf *bytes.Buffer) {
	t.Helper()
	if !bytes.HasPrefix(pdf.Bytes(), []byte("%PDF")) {
		t.Fatalf("%s não é um PDF", name)
	}
	if dir := os.Getenv("LABEL_PDF_DIR"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, name), pdf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func pageCount(pdf *bytes.Buffer) int {
	return bytes.Count(pdf.Bytes(), []byte("/Type /Page\n"))
}

func TestTemplateLifecycle(t *testing.T) {
	ctx, s, company := context.Background(), newTestService(), uuid.New()

	got, err := s.GetTemplate(ctx, company)
	if err != nil || !got.IsDefault || got.Logo != "" || len(got.Config.Elements) == 0 {
		t.Fatalf("esperava o modelo padrão, obteve %+v %v", got, err)
	}

	if err := s.SaveTemplate(ctx, company, domain.TemplateRequest{Config: thermalConfig(), Logo: logoDataURL()}); err != nil {
		t.Fatal(err)
	}
	got, err = s.GetTemplate(ctx, company)
	if err != nil || got.IsDefault || got.Logo == "" || got.Config.Paper.PageWidth != 60 {
		t.Fatalf("modelo salvo não voltou: %+v %v", got, err)
	}
	if other, _ := s.GetTemplate(ctx, uuid.New()); !other.IsDefault {
		t.Fatal("o modelo de uma empresa apareceu para outra")
	}

	if err := s.ResetTemplate(ctx, company); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.GetTemplate(ctx, company); !got.IsDefault {
		t.Fatal("deveria ter voltado ao padrão")
	}
}

func TestSaveTemplate_InvalidIsNotStored(t *testing.T) {
	ctx, s, company := context.Background(), newTestService(), uuid.New()
	config := thermalConfig()
	config.Paper.Columns = 2

	var invalid *domain.ValidationError
	if err := s.SaveTemplate(ctx, company, domain.TemplateRequest{Config: config}); !errors.As(err, &invalid) {
		t.Fatalf("esperava ValidationError, obteve %v", err)
	}
	if got, _ := s.GetTemplate(ctx, company); !got.IsDefault {
		t.Fatal("modelo inválido foi salvo")
	}
}

func TestGenerateProductsLabelPDF(t *testing.T) {
	ctx, s, company := context.Background(), newTestService(), uuid.New()
	request := []domain.GenetareTagProductRequest{{ProductId: uuid.New(), Quantity: 66}}

	pdf, err := s.GenerateProductsLabelPDF(ctx, company, request)
	if err != nil {
		t.Fatal(err)
	}
	if n := pageCount(pdf); n != 2 {
		t.Errorf("66 etiquetas no modelo padrão: esperava 2 folhas, obteve %d", n)
	}
	dumpPDF(t, "default.pdf", pdf)

	if err := s.SaveTemplate(ctx, company, domain.TemplateRequest{Config: thermalConfig(), Logo: logoDataURL()}); err != nil {
		t.Fatal(err)
	}
	// Sem quantidade: uma por peça em estoque (3), uma por página no rolo
	pdf, err = s.GenerateProductsLabelPDF(ctx, company, []domain.GenetareTagProductRequest{{ProductId: uuid.New()}})
	if err != nil {
		t.Fatal(err)
	}
	if n := pageCount(pdf); n != 3 {
		t.Errorf("esperava 3 páginas no rolo, obteve %d", n)
	}
	dumpPDF(t, "thermal.pdf", pdf)

	// Logo de fundo: primeira camada, etiqueta inteira e translúcido
	background := thermalConfig()
	background.Elements[0] = domain.Element{ID: "1", Type: domain.ElementLogo, Width: 60, Height: 40, Align: "center", Opacity: 0.2}
	pdf, err = s.PreviewPDF(ctx, company, domain.TemplateRequest{Config: background, Logo: logoDataURL()})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(pdf.Bytes(), []byte("/ca 0.2")) {
		t.Error("a opacidade do logo não foi para o PDF")
	}
	dumpPDF(t, "background.pdf", pdf)

	request[0].Quantity = domain.MaxLabelsPerSheetRequest + 1
	if _, err := s.GenerateProductsLabelPDF(ctx, company, request); !errors.Is(err, domain.ErrTooManyLabels) {
		t.Errorf("esperava ErrTooManyLabels, obteve %v", err)
	}
}

func TestPreviewPDF(t *testing.T) {
	pdf, err := newTestService().PreviewPDF(context.Background(), uuid.New(), domain.TemplateRequest{Config: domain.DefaultConfig()})
	if err != nil {
		t.Fatal(err)
	}
	if n := pageCount(pdf); n != 1 {
		t.Errorf("esperava uma folha de teste, obteve %d", n)
	}
}
