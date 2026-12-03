package domain

import (
	"strings"

	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/normalize"
)

// Normalize aplica o padrão de gravação (ver pacote normalize) antes de salvar
func (r *CreateBillCategoriesRequest) Normalize() {
	r.Name = normalize.Text(r.Name)
	r.Description = strings.TrimSpace(r.Description)
}
