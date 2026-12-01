package domain

import "github.com/ProTrack-Solutions/protrack-api/internal/adapters/normalize"

// Normalize aplica o padrão de gravação (ver pacote normalize) antes de salvar
func (r *CreateUserParams) Normalize() {
	r.Name = normalize.Text(r.Name)
	r.Email = normalize.Email(r.Email)
	r.Username = normalize.Code(r.Username)
}

// Normalize aplica o padrão de gravação (ver pacote normalize) antes de salvar
func (r *UpdateUserRequest) Normalize() {
	r.Name = normalize.Text(r.Name)
	r.Email = normalize.Email(r.Email)
	r.Username = normalize.Code(r.Username)
}

// Normalize aplica o padrão de gravação (ver pacote normalize) antes de salvar
func (r *UpdateOwnProfileRequest) Normalize() {
	r.Name = normalize.Text(r.Name)
	r.Email = normalize.Email(r.Email)
	r.Username = normalize.Code(r.Username)
}
