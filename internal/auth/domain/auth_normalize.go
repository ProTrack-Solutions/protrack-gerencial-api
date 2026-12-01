package domain

import "github.com/ProTrack-Solutions/protrack-api/internal/adapters/normalize"

// Normalize aplica o padrão de gravação (ver pacote normalize) antes de salvar
func (r *RegisterRequest) Normalize() {
	r.User.Name = normalize.Text(r.User.Name)
	r.User.Email = normalize.Email(r.User.Email)
	r.User.Username = normalize.Code(r.User.Username)
	r.User.Document = normalize.Document(r.User.Document)

	c := &r.Company
	c.Name = normalize.Text(c.Name)
	c.TradeName = normalize.Text(c.TradeName)
	c.Document = normalize.Document(c.Document)
	c.Email = normalize.Email(c.Email)
	c.Phone = normalize.Phone(c.Phone)
	c.Website = normalize.Code(c.Website)
	c.AddressStreet = normalize.Text(c.AddressStreet)
	c.AddressNumber = normalize.Text(c.AddressNumber)
	c.AddressComplement = normalize.Text(c.AddressComplement)
	c.AddressNeighborhood = normalize.Text(c.AddressNeighborhood)
	c.AddressCity = normalize.Text(c.AddressCity)
	c.AddressState = normalize.UF(c.AddressState)
	c.AddressZipcode = normalize.ZipCode(c.AddressZipcode)
	c.AddressCountry = normalize.Text(c.AddressCountry)
}
