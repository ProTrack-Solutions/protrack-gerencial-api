package domain

import (
	"strings"

	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/normalize"
)

// Normalize aplica o padrão de gravação (ver pacote normalize) antes de salvar
func (r *CreateProductRequest) Normalize() {
	r.Name = normalize.Text(r.Name)
	r.Description = strings.TrimSpace(r.Description)
	r.Barcode = normalize.Code(r.Barcode)
	r.Size = normalize.Text(r.Size)
	r.Unit = normalize.Text(r.Unit)
}

// Normalize aplica o padrão de gravação (ver pacote normalize) antes de salvar
func (r *UpdateProductRequest) Normalize() {
	r.Name = normalize.Text(r.Name)
	r.Description = strings.TrimSpace(r.Description)
	r.Barcode = normalize.Code(r.Barcode)
	r.Size = normalize.Text(r.Size)
	r.Unit = normalize.Text(r.Unit)
}
