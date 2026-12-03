package domain

import "github.com/ProTrack-Solutions/protrack-api/internal/adapters/normalize"

// Normalize aplica o padrão de gravação (ver pacote normalize) antes de salvar
func (r *CreatePaymentMethodRequest) Normalize() {
	r.Name = normalize.Text(r.Name)
}
