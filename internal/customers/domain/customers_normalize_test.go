package domain

import "testing"

func TestCreateCustomersRequestNormalize(t *testing.T) {
	r := CreateCustomersRequest{
		FullName:       "  Maria   da Silva ",
		Cpf:            "123.456.789-09",
		Whatsapp:       "(11) 98765-4321",
		MobilePhone:    "+55 11 98765-4321",
		HomePhone:      "",
		Email:          " Maria@Email.COM ",
		AddressState:   "sp",
		AddressZipcode: "01310-100",
	}
	r.Normalize()

	checks := map[string][2]string{
		"FullName":       {r.FullName, "Maria da Silva"},
		"Cpf":            {r.Cpf, "12345678909"},
		"Whatsapp":       {r.Whatsapp, "5511987654321"},
		"MobilePhone":    {r.MobilePhone, "5511987654321"},
		"HomePhone":      {r.HomePhone, ""},
		"Email":          {r.Email, "maria@email.com"},
		"AddressState":   {r.AddressState, "SP"},
		"AddressZipcode": {r.AddressZipcode, "01310100"},
	}
	for field, c := range checks {
		if c[0] != c[1] {
			t.Errorf("%s: got %q, want %q", field, c[0], c[1])
		}
	}
}
