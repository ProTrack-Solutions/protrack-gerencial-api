package validate

import (
	"errors"
	"unicode"
)

var (
	ErrPasswordTooShort = errors.New("a senha deve ter pelo menos 8 caracteres")
	ErrPasswordWeak     = errors.New("a senha deve ter pelo menos uma letra, um número e um caractere especial")
)

// ValidPassword valida se a senha tem pelo menos 8 caracteres e contém
// letra, número e caractere especial (símbolo ou pontuação).
func ValidPassword(password string) error {
	if len(password) < 8 {
		return ErrPasswordTooShort
	}

	hasNumber := false
	hasLetter := false
	hasSpecialCharacter := false

	for _, c := range password {
		switch {
		case unicode.IsNumber(c):
			hasNumber = true
		case unicode.IsLetter(c):
			hasLetter = true
		case unicode.IsSymbol(c) || unicode.IsPunct(c):
			hasSpecialCharacter = true
		}
	}

	if !hasNumber || !hasLetter || !hasSpecialCharacter {
		return ErrPasswordWeak
	}

	return nil
}
