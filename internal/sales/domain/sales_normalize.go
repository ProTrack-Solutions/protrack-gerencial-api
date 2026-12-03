package domain

import "github.com/ProTrack-Solutions/protrack-api/internal/adapters/normalize"

// Normalize aplica o padrão de gravação (ver pacote normalize) antes de salvar
func (r *CreateSaleRequest) Normalize() {
	r.BuyerDocument = normalize.Document(r.BuyerDocument)
}
