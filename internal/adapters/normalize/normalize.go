// Package normalize define o padrão de como os dados de texto são gravados no banco.
//
// Regras:
//   - Text: remove espaços nas pontas e espaços repetidos (nomes, endereço, cidade...)
//   - Email: Text + minúsculas
//   - Digits: só dígitos (CPF, CNPJ, CEP)
//   - Phone: só dígitos com DDI 55 (ex: 5511987654321), pronto pro WhatsApp
//   - UF: sigla do estado em maiúsculas (ex: SP)
//
// A migration 000069_normalize_existing_data aplica as mesmas regras nos dados antigos;
// qualquer mudança aqui precisa ser refletida lá.
package normalize

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// BrazilDDI é o código do país adicionado aos telefones nacionais
const BrazilDDI = "55"

// Text remove espaços nas pontas e colapsa espaços internos repetidos
func Text(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// Email remove espaços e deixa tudo minúsculo
func Email(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), ""))
}

// Digits mantém só os dígitos 0-9
func Digits(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Document deixa CPF/CNPJ só com dígitos
func Document(s string) string { return Digits(s) }

// ZipCode deixa o CEP só com dígitos
func ZipCode(s string) string { return Digits(s) }

// Phone deixa o telefone só com dígitos e com o DDI 55.
// Números nacionais (10 ou 11 dígitos, com DDD) ganham o 55; zeros de discagem
// à esquerda (ex: 011..., 0055...) são removidos. Outros tamanhos ficam só com
// os dígitos, sem adivinhar o país.
func Phone(s string) string {
	d := strings.TrimLeft(Digits(s), "0")
	if len(d) == 10 || len(d) == 11 {
		return BrazilDDI + d
	}
	return d
}

// UF deixa a sigla do estado em maiúsculas. Valores que não são sigla
// (ex: "São Paulo" num campo maior) só recebem o tratamento de Text.
func UF(s string) string {
	t := Text(s)
	if utf8.RuneCountInString(t) == 2 {
		return strings.ToUpper(t)
	}
	return t
}

// Code limpa códigos (código de barras, SKU): sem espaços em lugar nenhum
func Code(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

// Ptr aplica fn num *string sem perder o nil (usado em requests de update parcial)
func Ptr(p *string, fn func(string) string) *string {
	if p == nil {
		return nil
	}
	v := fn(*p)
	return &v
}
