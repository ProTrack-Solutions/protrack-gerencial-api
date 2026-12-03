package validate

import (
	"errors"
	"testing"
)

func TestValidPassword(t *testing.T) {
	tests := []struct {
		password string
		want     error
	}{
		{"Ab1!", ErrPasswordTooShort},
		{"abcdefgh1", ErrPasswordWeak},
		{"abcdefgh!", ErrPasswordWeak},
		{"12345678!", ErrPasswordWeak},
		{"senha com espaco 1", ErrPasswordWeak},
		{"Senha123!", nil},
		{"Sénha-123", nil},
	}
	for _, tt := range tests {
		if got := ValidPassword(tt.password); !errors.Is(got, tt.want) {
			t.Errorf("ValidPassword(%q) = %v, esperado %v", tt.password, got, tt.want)
		}
	}
}
