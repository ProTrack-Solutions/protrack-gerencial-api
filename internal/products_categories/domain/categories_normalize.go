package domain

import "github.com/ProTrack-Solutions/protrack-api/internal/adapters/normalize"

// Normalize aplica o padrão de gravação (ver pacote normalize) antes de salvar
func (r *CreateProductCategoryRequest) Normalize() {
	r.Name = normalize.Text(r.Name)
	r.Color = normalize.Code(r.Color)
}

// Normalize aplica o padrão de gravação (ver pacote normalize) antes de salvar
func (r *UpdateProductCategoryRequest) Normalize() {
	r.Name = normalize.Text(r.Name)
	r.Color = normalize.Code(r.Color)
}
