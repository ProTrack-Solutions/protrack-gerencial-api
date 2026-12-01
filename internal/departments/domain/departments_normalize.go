package domain

import (
	"strings"

	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/normalize"
)

// Normalize aplica o padrão de gravação (ver pacote normalize) antes de salvar
func (r *CreateDepartmentParams) Normalize() {
	r.Name = normalize.Text(r.Name)
	r.Description = strings.TrimSpace(r.Description)
}

// Normalize aplica o padrão de gravação (ver pacote normalize) antes de salvar
func (r *UpdateDepartmentParams) Normalize() {
	r.Name = normalize.Text(r.Name)
	r.Description = strings.TrimSpace(r.Description)
}
