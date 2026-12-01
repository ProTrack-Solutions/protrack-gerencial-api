package domain

import "github.com/ProTrack-Solutions/protrack-api/internal/adapters/normalize"

// Normalize aplica o padrão de gravação (ver pacote normalize) antes de salvar
func (r *CreateVendorsRequest) Normalize() {
	r.Name = normalize.Text(r.Name)
	r.TaxID = normalize.Document(r.TaxID)
	r.Email = normalize.Email(r.Email)
	r.Phone = normalize.Phone(r.Phone)
	r.PostalCode = normalize.ZipCode(r.PostalCode)
	r.AddressLine1 = normalize.Text(r.AddressLine1)
	r.AddressLine2 = normalize.Text(r.AddressLine2)
	r.Number = normalize.Text(r.Number)
	r.Neighborhood = normalize.Text(r.Neighborhood)
	r.City = normalize.Text(r.City)
	r.State = normalize.UF(r.State)
	r.Country = normalize.Text(r.Country)
}

// Normalize aplica o padrão de gravação (ver pacote normalize) antes de salvar
func (r *UpdateVendorsRequest) Normalize() {
	r.Name = normalize.Text(r.Name)
	r.TaxID = normalize.Document(r.TaxID)
	r.Email = normalize.Email(r.Email)
	r.Phone = normalize.Phone(r.Phone)
	r.PostalCode = normalize.ZipCode(r.PostalCode)
	r.AddressLine1 = normalize.Text(r.AddressLine1)
	r.AddressLine2 = normalize.Text(r.AddressLine2)
	r.Number = normalize.Text(r.Number)
	r.Neighborhood = normalize.Text(r.Neighborhood)
	r.City = normalize.Text(r.City)
	r.State = normalize.UF(r.State)
	r.Country = normalize.Text(r.Country)
}
