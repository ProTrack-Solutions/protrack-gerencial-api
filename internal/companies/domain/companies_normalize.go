package domain

import "github.com/ProTrack-Solutions/protrack-api/internal/adapters/normalize"

// Normalize aplica o padrão de gravação (ver pacote normalize) antes de salvar
func (r *CreateCompanyParams) Normalize() {
	r.Name = normalize.Text(r.Name)
	r.TradeName = normalize.Text(r.TradeName)
	r.Document = normalize.Document(r.Document)
	r.Email = normalize.Email(r.Email)
	r.Phone = normalize.Phone(r.Phone)
	r.Website = normalize.Code(r.Website)
	r.AddressStreet = normalize.Text(r.AddressStreet)
	r.AddressNumber = normalize.Text(r.AddressNumber)
	r.AddressComplement = normalize.Text(r.AddressComplement)
	r.AddressNeighborhood = normalize.Text(r.AddressNeighborhood)
	r.AddressCity = normalize.Text(r.AddressCity)
	r.AddressState = normalize.UF(r.AddressState)
	r.AddressZipcode = normalize.ZipCode(r.AddressZipcode)
	r.AddressCountry = normalize.Text(r.AddressCountry)
}

// Normalize aplica o padrão de gravação (ver pacote normalize) antes de salvar
func (r *UpdateCompanyRequest) Normalize() {
	r.Name = normalize.Text(r.Name)
	r.TradeName = normalize.Text(r.TradeName)
	r.Document = normalize.Document(r.Document)
	r.Email = normalize.Email(r.Email)
	r.Phone = normalize.Phone(r.Phone)
	r.Website = normalize.Code(r.Website)
	r.AddressStreet = normalize.Text(r.AddressStreet)
	r.AddressNumber = normalize.Text(r.AddressNumber)
	r.AddressComplement = normalize.Text(r.AddressComplement)
	r.AddressNeighborhood = normalize.Text(r.AddressNeighborhood)
	r.AddressCity = normalize.Text(r.AddressCity)
	r.AddressState = normalize.UF(r.AddressState)
	r.AddressZipcode = normalize.ZipCode(r.AddressZipcode)
	r.AddressCountry = normalize.Text(r.AddressCountry)
}
