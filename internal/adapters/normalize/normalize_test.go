package normalize

import "testing"

func TestNormalize(t *testing.T) {
	cases := []struct {
		name string
		fn   func(string) string
		in   string
		want string
	}{
		{"text trim", Text, "  João   da\tSilva \n", "João da Silva"},
		{"text nbsp", Text, "Loja Centro", "Loja Centro"},
		{"text empty", Text, "   ", ""},
		{"email", Email, "  Joao.Silva@Gmail.COM ", "joao.silva@gmail.com"},
		{"cpf mask", Document, "123.456.789-09", "12345678909"},
		{"cnpj mask", Document, "12.345.678/0001-95", "12345678000195"},
		{"cep", ZipCode, "01310-100", "01310100"},
		{"phone mobile mask", Phone, "(11) 98765-4321", "5511987654321"},
		{"phone landline", Phone, "11 3456-7890", "551134567890"},
		{"phone already ddi", Phone, "+55 11 98765-4321", "5511987654321"},
		{"phone trunk zero", Phone, "011 98765-4321", "5511987654321"},
		{"phone 0055", Phone, "0055 11 98765 4321", "5511987654321"},
		{"phone short", Phone, "98765-4321", "987654321"},
		{"phone empty", Phone, "", ""},
		{"uf", UF, " sp ", "SP"},
		{"uf name", UF, " são  paulo ", "são paulo"},
		{"code", Code, " 789 1234 5678 ", "78912345678"},
	}
	for _, c := range cases {
		if got := c.fn(c.in); got != c.want {
			t.Errorf("%s: %q -> %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

func TestPtr(t *testing.T) {
	if Ptr(nil, Text) != nil {
		t.Fatal("nil deve continuar nil")
	}
	s := "  a  b "
	if got := *Ptr(&s, Text); got != "a b" {
		t.Fatalf("got %q", got)
	}
}
