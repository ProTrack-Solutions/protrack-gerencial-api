package generator

import (
	"bytes"
	"fmt"
	"math"
	"strings"

	"github.com/ProTrack-Solutions/protrack-api/internal/label/domain"
	"github.com/boombuler/barcode/code128"
	"github.com/go-pdf/fpdf"
)

const (
	labelLogoName = "label-logo"
	mmPerPt       = 25.4 / 72
	// Altura da linha em relação à fonte. O editor do front (labelRender.ts) usa
	// os mesmos números para a prévia bater com o PDF.
	labelLineHeight = 1.15
	labelMinFont    = 3.0
	// Área em branco exigida de cada lado do Code 128, em módulos
	barcodeQuietZone = 10
)

// GenerateLabelSheetPDF distribui as etiquetas pelas folhas do modelo
func GenerateLabelSheetPDF(products []domain.GenetareTagProduct, template domain.Template) (*bytes.Buffer, error) {
	paper := template.Config.Paper
	pdf := fpdf.NewCustom(&fpdf.InitType{
		OrientationStr: "P",
		UnitStr:        "mm",
		Size:           fpdf.SizeType{Wd: paper.PageWidth, Ht: paper.PageHeight},
	})
	pdf.SetAutoPageBreak(false, 0)
	pdf.SetMargins(0, 0, 0)
	pdf.SetCellMargin(0)
	pdf.AddPage()

	r := labelRenderer{pdf: pdf, tr: pdf.UnicodeTranslatorFromDescriptor("")}
	if len(template.Logo) > 0 {
		r.logo = pdf.RegisterImageOptionsReader(labelLogoName, fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(template.Logo))
	}

	perPage := paper.Columns * paper.Rows
	for index, product := range products {
		if index > 0 && index%perPage == 0 {
			pdf.AddPage()
		}
		col := index % perPage % paper.Columns
		row := index % perPage / paper.Columns
		x := paper.MarginLeft + float64(col)*(paper.LabelWidth+paper.SpacingX)
		y := paper.MarginTop + float64(row)*(paper.LabelHeight+paper.SpacingY)

		if template.Config.Border {
			pdf.SetLineWidth(0.2)
			pdf.SetDrawColor(180, 180, 180)
			pdf.Rect(x, y, paper.LabelWidth, paper.LabelHeight, "D")
		}
		for _, element := range template.Config.Elements {
			r.element(element, product, x+element.X, y+element.Y)
		}
	}

	var buffer bytes.Buffer
	if err := pdf.Output(&buffer); err != nil {
		return nil, fmt.Errorf("falha ao gerar buffer do PDF: %w", err)
	}
	return &buffer, nil
}

type labelRenderer struct {
	pdf  *fpdf.Fpdf
	tr   func(string) string
	logo *fpdf.ImageInfoType
}

func (r labelRenderer) element(e domain.Element, product domain.GenetareTagProduct, x, y float64) {
	switch e.Type {
	case domain.ElementLogo:
		r.drawLogo(e, x, y)
	case domain.ElementBarcode:
		r.drawBarcode(product.Barcode, x, y, e.Width, e.Height)
	case domain.ElementPrice:
		r.drawText(e, "R$ "+formatBRL(product.Amount), x, y)
	default:
		r.drawText(e, e.Value(product), x, y)
	}
}

// drawLogo encaixa o logo na caixa sem distorcer
func (r labelRenderer) drawLogo(e domain.Element, x, y float64) {
	if r.logo == nil || r.logo.Width() <= 0 || r.logo.Height() <= 0 {
		return
	}
	scale := math.Min(e.Width/r.logo.Width(), e.Height/r.logo.Height())
	w, h := r.logo.Width()*scale, r.logo.Height()*scale
	if e.Opacity > 0 && e.Opacity < 1 {
		r.pdf.SetAlpha(e.Opacity, "Normal")
		defer r.pdf.SetAlpha(1, "Normal")
	}
	r.pdf.ImageOptions(labelLogoName, x+alignOffset(e.Align, e.Width-w), y+(e.Height-h)/2, w, h, false, fpdf.ImageOptions{ImageType: "PNG"}, 0, "")
}

// drawBarcode desenha as barras como vetor: ficam nítidas em qualquer
// impressora e tamanho. Código que o Code 128 não aceita fica em branco.
func (r labelRenderer) drawBarcode(code string, x, y, w, h float64) {
	bc, err := code128.Encode(code)
	if err != nil {
		return
	}
	bars := bc.Bounds().Dx()
	module := w / float64(bars+2*barcodeQuietZone)
	isBar := func(i int) bool {
		red, _, _, _ := bc.At(i, 0).RGBA()
		return red == 0
	}

	r.pdf.SetFillColor(0, 0, 0)
	for i := 0; i < bars; {
		if !isBar(i) {
			i++
			continue
		}
		start := i
		for i < bars && isBar(i) {
			i++
		}
		r.pdf.Rect(x+float64(start+barcodeQuietZone)*module, y, float64(i-start)*module, h, "F")
	}
}

func (r labelRenderer) drawText(e domain.Element, value string, x, y float64) {
	if value == "" {
		return
	}
	style := ""
	if e.Bold {
		style = "B"
	}
	r.pdf.SetFont("Arial", style, e.FontSize)
	r.pdf.SetTextColor(0, 0, 0)

	measure := func(s string) float64 { return r.pdf.GetStringWidth(r.tr(s)) }
	size := e.FontSize
	var lines []string
	if e.ShrinksToFit() {
		if width := measure(value); width > e.Width {
			size = math.Max(labelMinFont, size*e.Width/width)
			r.pdf.SetFontSize(size)
		}
		lines = []string{value}
	} else {
		lines = wrapLabelText(value, e.Width, maxLabelLines(e.Height, size), measure)
	}

	lineHeight := size * mmPerPt * labelLineHeight
	top := y + (e.Height-lineHeight*float64(len(lines)))/2
	for i, line := range lines {
		r.pdf.SetXY(x, top+float64(i)*lineHeight)
		r.pdf.CellFormat(e.Width, lineHeight, r.tr(line), "", 0, alignCode(e.Align), false, 0, "")
	}
}

func maxLabelLines(height, fontSize float64) int {
	return max(1, int(math.Floor((height+0.05)/(fontSize*mmPerPt*labelLineHeight))))
}

// wrapLabelText quebra o texto em até maxLines linhas; o que sobrar vira "..."
func wrapLabelText(text string, width float64, maxLines int, measure func(string) float64) []string {
	var lines []string
	current := ""
	for _, word := range strings.Fields(text) {
		candidate := strings.TrimSpace(current + " " + word)
		if current == "" || measure(candidate) <= width {
			current = candidate
			continue
		}
		lines = append(lines, current)
		current = word
	}
	lines = append(lines, current)

	if len(lines) > maxLines {
		// Junta o resto na última linha para ela ser cortada onde a largura acabar
		lines = append(lines[:maxLines-1:maxLines-1], strings.Join(lines[maxLines-1:], " "))
	}
	for i, line := range lines {
		lines[i] = ellipsize(line, width, measure)
	}
	return lines
}

func ellipsize(text string, width float64, measure func(string) float64) string {
	if measure(text) <= width {
		return text
	}
	runes := []rune(text)
	for len(runes) > 0 {
		runes = runes[:len(runes)-1]
		if cut := strings.TrimRight(string(runes), " ") + "..."; measure(cut) <= width {
			return cut
		}
	}
	return ""
}

func alignOffset(align string, free float64) float64 {
	switch align {
	case "center":
		return free / 2
	case "right":
		return free
	}
	return 0
}

func alignCode(align string) string {
	switch align {
	case "center":
		return "C"
	case "right":
		return "R"
	}
	return "L"
}
