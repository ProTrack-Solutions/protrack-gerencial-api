package domain

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// ElementType é a informação que um campo da etiqueta mostra
type ElementType string

const (
	ElementLogo          ElementType = "logo"
	ElementName          ElementType = "name"
	ElementDescription   ElementType = "description"
	ElementPrice         ElementType = "price"
	ElementColor         ElementType = "color"
	ElementSize          ElementType = "size"
	ElementBarcode       ElementType = "barcode"
	ElementBarcodeNumber ElementType = "barcode_number"
	ElementCompanyName   ElementType = "company_name"
	ElementText          ElementType = "text" // texto livre digitado pelo usuário
)

var elementTypes = map[ElementType]bool{
	ElementLogo: true, ElementName: true, ElementDescription: true, ElementPrice: true,
	ElementColor: true, ElementSize: true, ElementBarcode: true, ElementBarcodeNumber: true,
	ElementCompanyName: true, ElementText: true,
}

// Element é um campo posicionado na etiqueta. Medidas em mm a partir do canto
// superior esquerdo da etiqueta; a fonte é em pt.
type Element struct {
	ID        string      `json:"id"`
	Type      ElementType `json:"type"`
	X         float64     `json:"x"`
	Y         float64     `json:"y"`
	Width     float64     `json:"width"`
	Height    float64     `json:"height"`
	FontSize  float64     `json:"font_size"`
	Bold      bool        `json:"bold"`
	Uppercase bool        `json:"uppercase"`
	Align     string      `json:"align"` // left | center | right
	Text      string      `json:"text"`  // só em ElementText
	// Só em ElementLogo: de 0 a 1; ausente ou 0 = opaco
	Opacity float64 `json:"opacity,omitempty"`
}

// Paper descreve a folha (ou rolo) e a grade de etiquetas nela, em mm
type Paper struct {
	PageWidth   float64 `json:"page_width"`
	PageHeight  float64 `json:"page_height"`
	LabelWidth  float64 `json:"label_width"`
	LabelHeight float64 `json:"label_height"`
	Columns     int     `json:"columns"`
	Rows        int     `json:"rows"`
	MarginLeft  float64 `json:"margin_left"`
	MarginTop   float64 `json:"margin_top"`
	SpacingX    float64 `json:"spacing_x"`
	SpacingY    float64 `json:"spacing_y"`
}

type Config struct {
	Paper Paper `json:"paper"`
	// Linha fina em volta de cada etiqueta, útil para recortar
	Border bool `json:"border"`
	// Em ordem de camada: o primeiro fica no fundo e o último na frente
	Elements []Element `json:"elements"`
}

// Template é o modelo pronto para imprimir. Logo é um PNG (nil = sem logo).
type Template struct {
	Config Config
	Logo   []byte
}

type TemplateResponse struct {
	Config Config `json:"config"`
	// Data URL do logo ("data:image/png;base64,..."); vazio = sem logo
	Logo string `json:"logo"`
	// true enquanto a empresa não salvou um modelo próprio
	IsDefault bool `json:"is_default"`
}

type TemplateRequest struct {
	Config Config `json:"config"`
	// Data URL PNG ou JPEG; vazio remove o logo
	Logo string `json:"logo"`
}

// ValidationError é um modelo recusado por culpa do que foi enviado (HTTP 400)
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

func invalid(format string, args ...any) error {
	return &ValidationError{Message: fmt.Sprintf(format, args...)}
}

const (
	MaxElements   = 30
	MaxTextLength = 120
	// Folga para arredondamento das medidas digitadas
	tolerance = 0.05
)

// DefaultConfig é a folha A4 de 65 etiquetas (5x13, 38,1 x 21,2 mm)
func DefaultConfig() Config {
	return Config{
		Paper: Paper{
			PageWidth: 210, PageHeight: 297,
			LabelWidth: 38.1, LabelHeight: 21.2,
			Columns: 5, Rows: 13,
			MarginLeft: 4.75, MarginTop: 10.7,
			SpacingX: 2.5, SpacingY: 0,
		},
		Border: true,
		Elements: []Element{
			{ID: "name", Type: ElementName, X: 2, Y: 1.2, Width: 34.1, Height: 2.7, FontSize: 6.5, Bold: true, Uppercase: true, Align: "left"},
			{ID: "price-label", Type: ElementText, Text: "Preço", X: 2, Y: 4, Width: 12, Height: 2.1, FontSize: 5, Bold: true, Uppercase: true, Align: "left"},
			{ID: "price", Type: ElementPrice, X: 2, Y: 6, Width: 20, Height: 3.5, FontSize: 8.5, Bold: true, Align: "left"},
			{ID: "color", Type: ElementColor, X: 19, Y: 4, Width: 17.1, Height: 2.3, FontSize: 5.5, Bold: true, Uppercase: true, Align: "right"},
			{ID: "size", Type: ElementSize, X: 23, Y: 6, Width: 13.1, Height: 3.7, FontSize: 9, Bold: true, Uppercase: true, Align: "right"},
			{ID: "barcode", Type: ElementBarcode, X: 2, Y: 9.8, Width: 34.1, Height: 6.5, Align: "center"},
			{ID: "barcode-number", Type: ElementBarcodeNumber, X: 2, Y: 16.8, Width: 34.1, Height: 2.4, FontSize: 5.5, Align: "center"},
		},
	}
}

// Validate garante que o modelo cabe no papel e que cada campo cabe na etiqueta
func (c Config) Validate() error {
	p := c.Paper
	if p.PageWidth < 10 || p.PageWidth > 420 || p.PageHeight < 10 || p.PageHeight > 420 {
		return invalid("o papel deve ter entre 10 e 420 mm de largura e de altura")
	}
	if p.LabelWidth < 10 || p.LabelHeight < 5 {
		return invalid("a etiqueta deve ter no mínimo 10 x 5 mm")
	}
	if p.Columns < 1 || p.Columns > 20 || p.Rows < 1 || p.Rows > 50 {
		return invalid("use de 1 a 20 colunas e de 1 a 50 linhas")
	}
	if p.MarginLeft < 0 || p.MarginTop < 0 || p.SpacingX < 0 || p.SpacingY < 0 {
		return invalid("margens e espaçamentos não podem ser negativos")
	}
	usedW := p.MarginLeft + float64(p.Columns)*p.LabelWidth + float64(p.Columns-1)*p.SpacingX
	usedH := p.MarginTop + float64(p.Rows)*p.LabelHeight + float64(p.Rows-1)*p.SpacingY
	if usedW > p.PageWidth+tolerance {
		return invalid("as colunas não cabem na largura do papel")
	}
	if usedH > p.PageHeight+tolerance {
		return invalid("as linhas não cabem na altura do papel")
	}

	if len(c.Elements) == 0 {
		return invalid("adicione pelo menos um campo à etiqueta")
	}
	if len(c.Elements) > MaxElements {
		return invalid("use no máximo %d campos na etiqueta", MaxElements)
	}
	for _, e := range c.Elements {
		if err := e.validate(p); err != nil {
			return err
		}
	}
	return nil
}

func (e Element) validate(p Paper) error {
	if !elementTypes[e.Type] {
		return invalid("campo de etiqueta desconhecido: %q", e.Type)
	}
	if utf8.RuneCountInString(e.ID) > 64 {
		return invalid("identificador de campo muito longo")
	}
	if e.Width < 1 || e.Height < 1 {
		return invalid("cada campo deve ter no mínimo 1 x 1 mm")
	}
	if e.X < -tolerance || e.Y < -tolerance ||
		e.X+e.Width > p.LabelWidth+tolerance || e.Y+e.Height > p.LabelHeight+tolerance {
		return invalid("há campos fora da área da etiqueta")
	}
	switch e.Align {
	case "left", "center", "right":
	default:
		return invalid("alinhamento de campo inválido")
	}
	if e.IsText() && (e.FontSize < 3 || e.FontSize > 72) {
		return invalid("o tamanho da fonte deve ficar entre 3 e 72")
	}
	if e.Opacity < 0 || e.Opacity > 1 {
		return invalid("a opacidade do logo deve ficar entre 0 e 1")
	}
	if utf8.RuneCountInString(e.Text) > MaxTextLength {
		return invalid("o texto livre deve ter no máximo %d caracteres", MaxTextLength)
	}
	return nil
}

func (e Element) IsText() bool {
	return e.Type != ElementLogo && e.Type != ElementBarcode
}

// ShrinksToFit diz se o campo diminui a fonte quando não cabe, em vez de cortar
// com "...": preço ou código cortado enganaria quem lê a etiqueta.
func (e Element) ShrinksToFit() bool {
	return e.Type == ElementPrice || e.Type == ElementBarcodeNumber || e.Type == ElementSize
}

// Has indica se o modelo usa algum campo do tipo informado
func (c Config) Has(t ElementType) bool {
	for _, e := range c.Elements {
		if e.Type == t {
			return true
		}
	}
	return false
}

// Value é o texto do campo para o produto (vazio = não imprime nada).
// O preço é formatado pelo gerador.
func (e Element) Value(p GenetareTagProduct) string {
	var v string
	switch e.Type {
	case ElementName:
		v = p.Name
	case ElementDescription:
		v = p.Description
	case ElementColor:
		v = p.Color
	case ElementSize:
		v = p.Size
	case ElementBarcodeNumber:
		v = p.Barcode
	case ElementCompanyName:
		v = p.CompanyName
	case ElementText:
		v = e.Text
	}
	v = strings.Join(strings.Fields(v), " ")
	if e.Uppercase {
		v = strings.ToUpper(v)
	}
	return v
}
