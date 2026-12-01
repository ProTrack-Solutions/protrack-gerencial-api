package domain

import "github.com/ProTrack-Solutions/protrack-api/internal/adapters/normalize"

// Normalize aplica o padrão de gravação (ver pacote normalize) antes de salvar
func (r *CreateCustomersRequest) Normalize() {
	r.FullName = normalize.Text(r.FullName)
	r.Cpf = normalize.Document(r.Cpf)
	r.Rg = normalize.Text(r.Rg)
	r.MaritalStatus = normalize.Text(r.MaritalStatus)
	r.Whatsapp = normalize.Phone(r.Whatsapp)
	r.MobilePhone = normalize.Phone(r.MobilePhone)
	r.HomePhone = normalize.Phone(r.HomePhone)
	r.Email = normalize.Email(r.Email)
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
func (r *UpdateCustomerRequest) Normalize() {
	r.FullName = normalize.Text(r.FullName)
	r.Cpf = normalize.Document(r.Cpf)
	r.Rg = normalize.Text(r.Rg)
	r.MaritalStatus = normalize.Text(r.MaritalStatus)
	r.Whatsapp = normalize.Phone(r.Whatsapp)
	r.MobilePhone = normalize.Phone(r.MobilePhone)
	r.HomePhone = normalize.Phone(r.HomePhone)
	r.Email = normalize.Email(r.Email)
	r.AddressStreet = normalize.Text(r.AddressStreet)
	r.AddressNumber = normalize.Text(r.AddressNumber)
	r.AddressComplement = normalize.Text(r.AddressComplement)
	r.AddressNeighborhood = normalize.Text(r.AddressNeighborhood)
	r.AddressCity = normalize.Text(r.AddressCity)
	r.AddressState = normalize.UF(r.AddressState)
	r.AddressZipcode = normalize.ZipCode(r.AddressZipcode)
	r.AddressCountry = normalize.Text(r.AddressCountry)
}
